-- LADO fork: the repository a single worker of a workspace plan without a
-- repos list works in, as the queue guessed it from the plan's paths (issue
-- #245, domain.LadoExecution.GuessedPRRepo).
--
-- lado_executions.pr_repo_guess is a child repository's folder
-- (workspace_repos.relative_path), or '' when the plan names its repositories
-- (pr_repos_json), for a single-repository project, a parts run, paths in
-- more than one child, and when the queue could not tell. It is kept apart
-- from pr_repos_json on purpose: the integration approval, the task's state,
-- settlement and the completion check read pr_repos_json and never this
-- column, so a guess holds no PR back. Executions recorded before this
-- migration keep their rows and read ''.
--
-- Down drops the column and keeps the rows.

-- +goose Up
ALTER TABLE lado_executions ADD COLUMN pr_repo_guess TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE lado_executions DROP COLUMN pr_repo_guess;
