# LADO 17. No orchestrator writes to a planned issue, and approval may ignore an issue change

Date: 2026-12-09
Status: Accepted. Decided in issue #134, plan revision 1, approved 2026-12-09. Extends plan workers ([adr/0007](0007-plan-workers.md)), the presence channel ([adr/0002](0002-human-presence-approval-channel.md)) and the enforcement points ([adr/0003](0003-enforcement-points.md)). Design in TDD §5.2 and §5.3.

## Context

LADO pins a task's issue with every plan revision: the snapshot of its title, body and the comments of people who can work on the repository (`domain.NewLadoIssueSnapshot`; LADO's own marked comments are left out). When the issue reads differently at dispatch, the queue entry becomes Review required with `issue_edited`, and approving the same revision again does not help, because the hash still differs. The plan has to be written again.

An orchestrator runs on the developer's account, so its comments are trusted comments. Its instructions said it may "create, edit, close and reopen issues and comment on them". On 2026-12-09, in another LADO project, an orchestrator recorded review notes and a decision as three issue comments on an issue whose revision 4 was waiting for approval, told the developer revision 4 already said the same, and revision 4 could no longer be approved: revision 5 had to be written. An orchestrator that knew the rule kept it only in its own memory.

## Decision

Three layers.

- **Instructions.** The orchestrator's LADO section (`ladotask.orchestratorSection`) says: do not comment on, or change the title or body of, the issue of a LADO task with a plan revision or a plan request in progress; why (LADO pins the issue with the plan, `issue_edited` blocks the revision's approval and the plan is written again); what to do instead (`POST /api/v1/lado/tasks/{taskId}/plan-requests` with a note to change the plan; the project memo or a LADO knowledge note to record a decision); that an issue with no plan yet, or no LADO task's issue, may be edited as before; and that LADO's hook refuses such a command. Every LADO orchestrator gets the rule, with no memory.
- **Hook guard.** The launch of a Claude Code orchestrator of a project in LADO mode carries `AO_LADO_ORCHESTRATOR=1` (`domain.LadoOrchestratorEnv`, set by `ladolaunch.LaunchValues`; never for workers, plan workers, Codex or other projects). Its PreToolUse and PermissionRequest hooks (`cli/lado_issue_guard.go`) read each Bash command with the push guard's shell splitter and find issue writes: `gh issue comment`, `gh issue close|reopen -c`, `gh issue edit` with a title or body flag, `glab issue note [create]`, `glab issue comment`, `glab issue update` with a title or description flag, `gh api` writes to `repos/<o>/<r>/issues/<n>/comments` or a PATCH of `repos/<o>/<r>/issues/<n>`, `glab api` writes to `projects/<id>/issues/<n>/notes` or a PUT of the issue, also inside `bash -c`, `eval` and `$( )`. The repository comes from the URL, `-R/--repo`, `GH_REPO` before the program, then the command folder's `remote.origin.url` (after `cd` and `git -C`), so another repository's issue of the same number is not refused in a multi-repository project; with none, the number alone is matched. Only then does the hook ask the daemon, `POST /api/v1/lado/issue-write-checks` (3 s), which decides with the session, the project and the task in one place (`ladotask.CheckIssueWrite`): an orchestrator session of a project in LADO mode, and a task that is not cancelled, completed or closed unmerged, whose issue matches and that has a plan revision or a pending plan request. A blocked write is denied with the daemon's message, naming the task and the plan request path, and recorded as the audit event `lado.issue_write_blocked` (actor `lado`, subject the task, payload session, issue, action, revision). Labels, assignees, milestones, closing and reopening without a comment change nothing LADO pins and pass without asking the daemon.
- **Approve ignoring the change.** When the issue changed since the plan, the task view shows what changed (title and body with their planned text, comments added, edited and removed, by comment id) and offers "Ignore changes and approve" in place of the plain approval. The renderer sends `acceptIssueChanges: true` over IPC with the issue hash the task view showed (`expectedIssueSnapshotSha256`). The desktop main process reads the task view from the daemon itself and refuses with `LADO_ISSUE_CHANGED_AGAIN` when the issue no longer reads as the one the developer saw, before any confirmation, so the view reloads and shows the new changes; it never signs the renderer's hash. Otherwise it names the changes and the first 12 characters of the issue hash in the native confirmation, and signs `{sha256, policySha256, acceptIssueSnapshotSha256}`, so the accepted hash is bound by the same presence proof as the plan and rule hashes. The daemon (`ladotask.ApprovePlanAcceptingIssue`) reads the issue again: when it reads as the revision pinned it, the approval is an ordinary one; when it no longer reads as the accepted hash, 409 `LADO_ISSUE_CHANGED_AGAIN`, so a comment that arrived after the developer looked is never accepted unseen. Otherwise it pins the accepted snapshot as a blob, stores its hash on the approval (`lado_plan_approvals.accepted_issue_snapshot_sha256`, LADO migration 0024) and adds `acceptedIssueSnapshot` and `issueChangesIgnored: true` to the `plan.approved` audit payload.
- **One comparison point.** The dispatcher and the task view compare the issue with `LadoTaskPlan.ExpectedIssueSHA256()`: the snapshot the valid newest approval accepted, otherwise the revision's. An issue that changes again after the accepted snapshot is `issue_edited` again.
- **Carry over on the same revision.** Approving the same revision again without accepting anything (after `rules_changed`, failed or blocked) carries the previous approval's accepted hash over, with `issueChangesCarried: true` in the audit payload. A carried hash that no longer matches the issue still stops at dispatch.
- **Ignored changes reach the next plan.** A later plan request pins the issue as it reads then, ignored changes included, with no mark that they were ignored. The developer's judgment goes to the plan worker as the request's note.

## What the guard does not stop

- Orchestrators other than Claude Code (Codex and others) get only the instructions.
- An orchestrator started before its project turned LADO mode on has no mark until it starts again.
- Writes through `curl`, a script file, an alias, `gh api graphql` (`addComment`), an MCP tool such as a GitHub MCP server, or a browser.
- Edits and deletes that name only a comment id (`issues/comments/<id>`).
- A daemon that does not answer: the hook lets the command through and records a hook failure (fail-open). A command the hook cannot read that contains `gh`/`glab issue` write words is refused with a request to write it as one plain command, as the push guard does.
- A person's own comments: they are not refused; the developer ignores them at approval.

The dispatcher's `issue_edited` check stays the last line for all of these.

## Alternatives

- **Refuse every issue write of an orchestrator.** Drafts and issues without a plan are the orchestrator's normal work.
- **Let the hook decide alone from a local list.** The hook would need the task table; the daemon already has the session kind, the LADO mode and the plan state.
- **Fail closed when the daemon is down.** One unreachable daemon would stop every `gh issue` use of the orchestrator; the instructions and the dispatcher still hold.
- **Leave LADO's comparison as it was and ask for a re-plan.** That is the cost the issue reports; most comments do not change the plan.
- **Mark ignored changes for the next plan worker.** The note already carries the developer's reasoning; a separate mark would add a second channel for the same thing.
- **A CHECK on the new column.** The service validates the format; `lado_plan_approvals` is referenced by other tables, so a rebuild for a CHECK, and a rebuilding down step, are avoided (`ALTER TABLE … DROP COLUMN`).

## Consequences

- A planned issue stays as it was pinned unless a person changes it, and a person's change no longer forces a new plan when it does not matter.
- An ignored approval is visible in the audit log and in the plan history (`acceptedIssueSnapshotSha256`, shown as "Issue changes ignored").
- The hook adds one daemon round trip only for commands that write an issue.
- `change_kinds` carried `db_schema` (migration 0024), `external_api` (the check route and the approval field) and `auth` (the hook decision and the signed field).
