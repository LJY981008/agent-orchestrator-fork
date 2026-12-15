# LADO 20. Rule change proposals: rule drafts from repeated review comments and verification failures, approved by the developer

Date: 2026-12-15
Status: Accepted. Decided in issue #125 (HAR-006), plan revision 2. Design in TDD §5.12; the routes in TDD §13; HARNESS §8 write contract 3.

## Context

HARNESS §8 promised that AI-proposed rule changes become a `RuleChangeProposal` that changes nothing before approval, and HAR-006 stayed "later". LADO already holds what such drafts need, per project:

- the human review comments on the PRs it verified (`pr_comment`, observed by upstream's SCM observer, which since #130 stores the provider's time in `created_at`);
- the failed items of its verification records (`lado_verifications.content_json`);
- the notes a developer left when asking for a new plan (`lado_plan_requests.note`);
- the knowledge pitfalls (#24, #113).

The approach the issue cites keeps a pattern only when it repeats in two or more PRs and a diff can show it, lets three critiques try to refute it, asks a person to approve what survives, and also proposes retiring rules.

## Decision

- **What counts as repeated is the code's call, per kind and per task.** A run reads, for one project, the PRs whose latest verification falls in the window (`windowDays`), each with its LADO task. Signals are the first comment of each human review thread (the thread's earliest row by `(created_at, rowid)`, never a string comparison of comment ids, so a worker's reply is left out; a thread whose first comment a bot wrote (`is_bot`) or AO's reviewer wrote goes whole. AO's reviewer posts as the PR's author, so its comments are told by their review run, `review_run.github_review_id = pr_comment.review_id`, as `pr.sql` tells them from a person's) and each failed verification item by `(kind, name or code)`. A candidate must cite signals of one kind that come from two different LADO tasks: inline review comments (with a file) with inline review comments, the same `(verifyKind, verifyName)` failure with itself (`domain.ValidateLadoRuleCandidate`). Several PRs of one task (a multi-repository task, part and integration PRs) count once; mixed citations are not added up.
- **A fixed order before any call.** ① signals some proposal already cites are left out; ② when no kind repeats in two tasks, the run ends `nothing_to_do` (`too_few_prs`) without calling the agent; ③ a scheduled run whose signal-key hash after ① equals that of the project's last judged run (`done` or `nothing_to_do`, never `failed`) ends `no_new_signals`. A failed or interrupted run is never the comparison, so a passing failure is tried again.
- **One background call per step, no session.** `session_manager.RunLadoBackgroundTask` runs upstream's `runRecordBackgroundTask` and `chat.Service.RunBackgroundTask` under a synthetic record (`lado-rules-<uuid>`): read-only, no network, no tools, ephemeral, a throwaway folder, the lowest effort. The model is the plan stage's (`ladotask.StageAgent`, #103); only Claude Code and Codex run (`agent_unsupported` otherwise). A run makes one draft call and one call per critique lens, at most four, each with a 10-minute limit. The draft prompt lists the project's pending, active approved and rejected proposals and says not to propose a rejected rule again.
- **Three critiques.** `prevents` (would it have stopped the cited mistakes), `false_positive` (would it flag ordinary changes), `checkable` (can a diff show it was kept, and is it not an existing rule or a rejected proposal). A candidate survives only when all three hold; a missing verdict is a refute. Dropped candidates stay in the run's `refuted` with the lens and reason.
- **Proposals and approval.** A surviving candidate is a pending `add` proposal in the project scope, enforcement `prompt`. Approving it, with the developer's changes to name, category, text and scope, calls `ladopolicy.Create` with the rule id `lado-rule-from-<proposal id>` and the proposal id in the audit payload; a retried approval finds that rule and returns it (Create checks the id before anything else), so a failure between the rule and the proposal's state leaves one rule. A retire proposal archives its target through `ladopolicy.Update` at the proposal's version; when the target was already archived by this proposal (`LastProposalID`), it finishes as approved; when the target changed otherwise, the proposal closes as `stale` (409 `LADO_RULE_PROPOSAL_STALE`). A rejection keeps its reason. A partial UNIQUE index on `(project_id, proposal_key)` for `pending` and `rejected` keeps a key from being proposed again; approvals and rejections run one at a time.
- **Retire candidates without the agent.** A user rule (not built-in, protected, a plan role or archived) whose latest version, last related signals (`lado_rule_proposal_hits`, from the draft's `hits`) and the first enabling are all older than `retireAfterDays` becomes a global retire proposal with the key `retire:<ruleId>:v<version>`.
- **Its own loop, off by default.** `service/ladoproposal` looks every ten minutes, like the chat retention and the gardener. Every look closes the retire proposals whose target changed; while enabled, it also makes due retire proposals and runs each LADO mode project whose last run is `intervalHours` old, one run at a time in the daemon. A run by hand works when off, skips the `no_new_signals` check, and answers the running run while one runs. Runs that called the agent in the last 24 hours are capped by `maxRunsPerDay` (409 `LADO_RULE_PROPOSAL_LIMIT`). The settings are daemon-wide: `enabled` (false), `intervalHours` 24-720 (168), `windowDays` 7-180 (60), `maxCandidates` 1-10 (3), `maxInputKiB` 8-128 (48), `maxRunsPerDay` 1-50 (5), `retireAfterDays` 30-365 (120).
- **The app.** Settings → Rules gets two cards above the protected rules: the pending proposals with their evidence, critiques, related rules and the impact of the chosen scope, and the run settings with a run by hand and the recent runs.

## Alternatives

- **A gardener-like session** (#113): it needs the gate, hooks, a CLI report path and a read-only session, its cost is open-ended, and its output is not structured. The materials fit in the prompt, so the agent needs no repository.
- **AO automations** for the schedule: they spawn sessions, which LADO mode blocks (#135), and they cost a session per run.
- **Counting PRs instead of tasks.** One task's front and back PRs, or its part and integration PRs, would make one mistake count twice.
- **Letting the agent decide what repeats.** Grouping comments that say the same thing is the agent's work, but whether the cited signals repeat is checked by the code, so a draft cannot cite one PR twice.

## Consequences and limits

- Blocking a rejected rule rests on the key and on the cited signals, which are never used again. The same rule in other words with a new key relies on the agent, which sees the rejected list in the draft and in the `checkable` critique.
- A retire candidate is a rule nothing has pointed at for a while, so a rule that is kept well can become one too. The app and this record state the criterion as "the last time related signals came".
- Upstream runs background calls at the lowest effort with no tools; LADO keeps that.
- The calls have no session, so upstream's usage accounting does not see them; `chat_spawn.go` skips its session-scoped usage recording for the synthetic id (one condition, TDD §1.2). The cost limit is the number of calls (four per run, `maxRunsPerDay`) and the input size (`maxInputKiB`).
- A verification record is one row per (execution, head), so a fail then pass on one head leaves no history to learn from (#126 may add it).
- Bot comments (`is_bot`) and AO's reviewer's comments are not material: external review bots repeat the same text on many PRs, and AO's reviewer is not a person's review.
- `pr.session_id` and `pr_comment` cascade on delete: deleting a finished worker session removes its PR's comments from the material.
- The background calls have no session and no tools, so they do not pass LADO's worker gate; they are not among the paths outside the gate (#138). A rule exists only through `ladopolicy` after a person approves; AO's own instructions (`agentRules`) are never a target.
- No notice is sent for a new proposal; that waits for #140.
- Follow-ups: revert and verification history (#126), the developer's edits before integration, review reruns on past PRs, validator rule proposals, per-project settings and a CLI, PR-level conversation comments, and bot comments as material.
