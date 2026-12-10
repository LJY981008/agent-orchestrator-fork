# LADO 18. LADO handles upstream sync PRs: upstream commits out of commit_messages, merge commits by default, a periodic check

Date: 2026-12-10
Status: Accepted. Decided in issue #136, plan revision 1. Extends the verification ([adr/0003](0003-enforcement-points.md)) and the separate migration track ([adr/0004](0004-data-same-db-separate-migration-track.md)). Design in TDD §1.4, §7.2 and §8.3; the sync procedure in `docs/LJY-PRD/upstream-sync.md`.

## Context

The first upstream sync (#130) showed three places where LADO could not handle a sync PR.

1. `commit_messages` judged every commit of `rev-list --no-merges <merge-base>..<head>` against the Korean rule. A sync PR brings thousands of the upstream's English commits, so the item failed and the integration approval was blocked. #130 and #132 turned the rule off for the project to approve.
2. The app's merge sent no method, and AO's merge filled in squash. #131 was squashed, the upstream's history was lost, and #132 (#133) had to correct it with `merge -s ours`.
3. The upstream grows by about 200 commits a week; nothing reminded anyone to sync every one or two weeks.

## Decision

- **A per-project upstream setting** in a new LADO table `lado_upstream_sync` (LADO migration 0025, one row per project, no foreign key): the git remote and branch of the upstream, the remote's URL pinned without credentials when saved, the periodic check's switch, interval (1-30 days, 7 by default), commit threshold (1-100000, 200) and overlap threshold (0-10000, 0 = not looked at), the sync task the last check created (`sync_task_id`, `sync_issue_ref`, kept apart from the last check's columns) and the last check. Not the global commit rule (it is global and bound to the approval snapshot) and not `lado_project_settings` (its upserts carry the `overlap_wait` default trap). An empty remote is off, the default. Only a project with one repository may set one, and the remote must have another URL than `origin`.
- **commit_messages leaves upstream commits out** (`service/ladoverify/upstream_commits.go`), only while the Korean rule is on, the verified repository is no workspace child and the remote still has the pinned URL. The upstream ref `refs/remotes/<remote>/<branch>` is fetched the way the base is (at most every `baseFetchEvery` in the loop, forced for an integration approval and its dry run, which undoes a hand-moved ref) and pinned with `RevParse` to one commit. That commit is both the `--not` of `CommitsExcluding` (merges included) and `details.upstream.sha`. Every non-merge fork commit is judged. Of the merge commits only those whose non-first parent the pinned commit reaches, the upstream merge commits, are judged, by subject alone (`merge: true`); another merge, such as a worker's merge of the base, is left out as before. `details.upstream = {sync, ref, sha, excluded, error?}` is added only when commits were left out or an upstream merge commit was judged (`sync: true`), or, with `error` `remote_changed` or `ref_missing` and nothing left out, for a PR with a merge commit. A PR without a merge commit keeps its details, and its record hash, byte for byte.
- **The server picks the merge method** (`ports.LadoMergeMethodAdvisor`, implemented by `*ladoverify.Service`). When a merge names no method, `ActionService.Merge` asks the gate after it let the merge through; the PR of an approved record with `upstream.sync` merges with a merge commit, any other with AO's squash. A method the request names is used as it is. An advisor read that fails stops the merge, since a sync PR squashed is worse than a merge retried. So the task dialog, LADO's merge after database changes (#97) and the mobile app, which send no method, merge a sync PR with a merge commit.
- **The app shows and offers the choice.** The integration action's merge gets "Merge commit / Squash"; a sync PR defaults to a merge commit, and choosing squash shows a warning without blocking (the issue asks for a warning). The task's tracked PR summaries carry `upstreamSync` (the store's summary query reads `"upstream":{"sync":true` from the record JSON, as it reads `base_overlap`), so the task dialog decides without the full record. The commit_messages row shows "N upstream commits left out (<ref> @sha7)" or the error.
- **A periodic check** (`service/ladoupstream`): every 30 minutes the loop checks the projects whose check is due (LADO mode, not archived, one repository, check on, interval passed, or 6 hours after a failed check). A check fetches the fork's default branch (`origin/HEAD`, else the project's default branch, else `main`) and the upstream branch, counts `mb..upstream` and the files both sides changed after the merge-base (`--no-renames`). No new commit records `up_to_date` and nothing else. Over a threshold, while no sync task is open, it creates one issue and pending task (`ladotask.CreateFromUpstreamSync`, source `''`) whose body names the pinned sha, the numbers, at most 50 overlapping files, the procedure and the merge commit; the returned task id is kept first, even with `LADO_ISSUE_CREATE_UNCONFIRMED` or `LADO_TASK_LINK_FAILED`, so a retry never creates a second issue. Otherwise it queues one orchestrator notice per upstream commit (`upstream_sync:<project>:<sha>`). A task is closed when it is gone or completed, cancelled or closed unmerged; a failed task can run again and counts as open. "Check now" ignores the interval.

## Alternatives

- **A setting in the global commit rule** (an `exclude_refs` config). Rules are global and pinned by approval snapshots; a per-project remote does not fit them, and changing it would move every snapshot.
- **Judge nothing a merge brings in.** A worker's own merge of an English-titled upstream merge commit would then pass unseen; the upstream merge commit's subject is the fork's text and stays judged.
- **Block squash for a sync PR.** The issue asks for a warning; a developer may have a reason, and the server still defaults to a merge commit.
- **Decide the method only in the app.** The task dialog, the database change merge and the mobile app send no method, so #131 could happen again through them.
- **A desktop presence proof for saving an upstream** (as #97). The URL pin, its comparison at each verification, the forced fetch on approval and the left-out count on the card close the same hole for now (open question).
- **A new `lado_tasks.source` value `upstream`.** The CHECK is `('', 'log')`; a new value needs a table rebuild.

## Consequences

- A sync PR passes `commit_messages` when the fork's commits and the upstream merge commit's subject are Korean, and merges with a merge commit from every merge path, so the next sync starts from the upstream's history.
- A PR that is no sync PR keeps its record hash and its squash merge.
- A forged upstream ref cannot pass commits: the approval re-fetches it, the URL must match, and the card names how many commits were left out and from which commit.
- Workspace projects cannot set an upstream yet; the check does not request a plan by itself (open questions of the plan).
- `change_kinds` carried `db_schema` (migration 0025) and `external_api` (the upstream-sync routes, `details.upstream`, `commits[].merge` and `upstreamSync` in the task summaries).
