---
name: lado-workspace-runs
description: How LADO decides which child repository of a workspace (multi-repository) project an execution works in and opens its pull requests in - LadoPlanRepos, LadoIssueWorkspaceRepo, singleWorkerRepos - what PRRepos, PRReposFirm and GuessedPRRepo mean, which code reads each, and why the guess must never decide anything. Use before changing how a workspace run picks, records, waits for or shows its repositories.
---

# LADO workspace runs

How a LADO execution of a workspace project knows its repositories. The code wins over this file; when they differ, follow the code and fix this file. Sources, by function name (line numbers drift):

- `backend/internal/domain/lado_parts.go`: `LadoPlanRepos`, `LadoPlanOutsideRepos`
- `backend/internal/domain/lado_pr_repo.go`: `LadoIssueWorkspaceRepo`, `LadoMatchWorkspaceRepo`
- `backend/internal/domain/lado_queue.go`: the `LadoExecution` fields, `MissingPRRepos`, `LadoMergeBlockers`
- `backend/internal/domain/lado_task.go`: `LadoExecution.taskState`
- `backend/internal/service/ladoqueue/dispatch.go`: `taskRepos`, `singleWorkerRepos`; `recovery.go`: `relink`, `workerRepos`; `parts.go`: the integration worker
- `backend/internal/storage/sqlite/queries/lado_multi_repo.sql`: `SettleLadoExecutionsFromTrackedPRs`
- `backend/internal/service/ladoskill/repo.go`: `sessionRepos`
- `frontend/src/renderer/components/lado/lado-task-status.ts`: `ladoRunRepository`, `ladoMissingPRRepos`, `ladoMergeable`

A workspace project is a folder whose children are git repositories. A child is named by its slash-separated folder under the workspace (`back`, `apps/front`), without a leading or trailing `/`. A single-repository project has no children, and none of this applies to it: every field below stays empty.

## 1. Which repositories a plan runs in

`domain.LadoPlanRepos(plan, childRelatives, issueRelative)`:

1. The plan's `repos` list, as written, when it has one. Its order is the order the pull requests merge.
2. Without it, the children the plan's `affected_paths` and its parts' paths lie in decide. A path lies in a child when its fixed prefix starts with the child's folder; a glob such as `**` lies in no child.
   - Paths in exactly one child: that child.
   - Paths in no child: `issueRelative`, the child holding the task's issue (`""` for a single repository or the workspace root).
   - Paths in two or more children: no answer, a `LadoPlanReposMissing` problem. Such a plan needs a `repos` list that says the merge order.

The plan check, a workspace worker's skill section and the queue use the same rule, so they agree.

## 2. The issue's repository

`domain.LadoIssueWorkspaceRepo(children, repo)` is the first child whose origin is the issue's repository (`LadoSameRepo`); a child whose origin LADO cannot read never matches. `ladoqueue.taskRepos` uses it to find the issue's child, and fails the dispatch when no child matches.

Do not confuse it with `domain.LadoMatchWorkspaceRepo`, which places a pull request in a child: that one also has a suffix rule for a GitLab served under a relative URL root. `LadoIssueWorkspaceRepo` has no such rule.

## 3. What a single worker's execution records

`ladoqueue.singleWorkerRepos(plan, issue, children)` returns `(PRRepos, GuessedPRRepo)`. A new execution (`dispatch.go`) and an execution relinked after a daemon restart (`recovery.go`, `relink` through `workerRepos`) both call it, so they record the same:

| Plan and project | `PRRepos` | `GuessedPRRepo` |
| --- | --- | --- |
| Has a `repos` list | the list | `""` |
| Single-repository project (`children` nil) | none | `""` |
| Has parts | none | `""` |
| Workspace, no `repos`, paths in one child or in none | none | that child, or the issue's child |
| Workspace, no `repos`, paths in several children | none | `""` |

`workerRepos` also records no guess when it cannot read the task, its plan or the project's repositories after a restart, or when the plan is no longer the entry's.

A parts run's integration worker (`parts.go`) records instead the repositories its parts actually changed, with `PRReposFirm` true.

## 4. What the fields mean

- **`PRRepos`**: the repositories the execution is expected to open a pull request in, in merge order: what the plan's `repos` declared, or what a parts run changed. Empty when nobody named them.
- **`PRReposFirm`**: `PRRepos` are facts (the integration worker's changed repositories). Without it they are a declaration: a declared repository with no pull request stops being waited for once the worker reported done or its session ended (`MissingPRRepos`).
- **`GuessedPRRepo`**: one child, a guess from the plan's paths for a single worker of a workspace plan without `repos`. It is not where the worker opened its pull request. It is stored in the column `pr_repo_guess`, trimmed of `/`.

API: the task read (`GET /api/v1/lado/tasks`) gives `execution.prRepos` and, apart from it, `execution.guessedPrRepo`; each is omitted when empty. The execution read (`GET /api/v1/lado/executions/{sessionId}`) has `prRepos` and `prReposFirm` but no guess.

## 5. Who reads what

`PRRepos` (with `PRReposFirm`) decides:

- the integration approval: `ladoverify` `approve.go` refuses it with the reason `pr_missing` (and `missingRepos`) while `MissingPRRepos` is not empty, and waits for reported PRs it still attaches when `PRRepos` names more than one repository;
- the task's state: `LadoExecution.taskState` keeps it Validating with `pr_missing` for a repository without a tracked PR;
- settlement: `SettleLadoExecutionsFromTrackedPRs` waits for every repository of `pr_repos_json` (a firm list always, a declared one while the session runs and its worker is not done);
- the completion check: `ladotask` `completion.go` (`readWorkerFolder`) reads only the repositories in `PRRepos`, or the whole worker folder, every child of a workspace, when it is empty;
- the merge order: `LadoMergeBlockers` and, in the app, `ladoMergeable` hold a pull request until those of earlier repositories in `PRRepos` merged;
- the app's missing list: `ladoMissingPRRepos` names the `prRepos` without a tracked pull request.

`GuessedPRRepo` is read in exactly two places, both for display or placement:

- `ladoskill` `sessionRepos` places a worker's skill report in a repository: tracked PRs first, then `PRRepos`, then the guess, then the part's and the plan's repositories;
- the task view (`LadoTaskDialog`) shows `guessedPrRepo` through `ladoRunRepository` (section 7).

## 6. Never let the guess decide

Do not read `GuessedPRRepo` in the integration approval, the task's state, settlement, the completion check or the merge order, and never merge it into `PRRepos` (nor into the app's `LadoRunPRs` type or `ladoMissingPRRepos`). Why: the worker may open its pull request in another child than the guess. A run waiting for a pull request in the guessed child would wait for one that never comes, and a completion check that read only the guessed child would miss changes in the others.

Tests that pin this and must pass unchanged:

- `TestLadoGuessedPRRepoDecidesNothing` (`domain`): an execution with a guess reads the same as one without for missing repositories, merge blockers and the task's state;
- `TestApproveTaskIgnoresTheGuessedRepository` (`ladoverify`): a PR in another repository than the guess is approved alone;
- `TestCompletionReadsEveryRepositoryWithAGuess` (`ladotask`): the completion check reads every child;
- `TestLadoGuessedPRRepoSettlesWithAPRInAnotherRepository` (`store`): the execution settles with a PR in another repository.

## 7. How the task view shows a run's repository

`ladoRunRepository(execution)` returns one value, `{ repo, guessed }` or `undefined`, so the guess and a pull request's repository never show together. The first matching row wins:

| Run | Result |
| --- | --- |
| `guessedPrRepo` empty, or `prRepos` set | nothing (the view as before) |
| No `pr` and no `trackedPrs` | the guess, `guessed: true` |
| One tracked PR with a `repo` | that PR's repository, `guessed: false` (also once merged or closed) |
| One tracked PR with an empty `repo`, or only `pr` | nothing: LADO does not know the PR's repository yet |
| Two or more tracked PRs | nothing: the `lado-run-prs` list names their repositories |

`RunStatus` in `LadoTaskDialog.tsx` shows the guess after the Open session button as `lado.view.guessedRepo` ("Expected repository") and the folder, muted, with `lado.view.guessedRepoHint` as its title (`data-testid="lado-run-guessed-repo"`), and a pull request's repository right after its PR link in `text-foreground` (`data-testid="lado-run-pr-repo"`). Both stay outside the `role="status"` span, which announces only the state. Only runs with a guess get either line, so a single-repository project looks as before.
