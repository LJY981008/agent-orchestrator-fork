# LADO 35. One "My turn" page lists every LADO project's decisions; the daemon decides whose turn a task is once and every screen reads that verdict

Date: 2026-12-30
Status: Accepted. Decided in issue #280, plan revision 1. The plan named this record 0034; that number went to [adr/0034](0034-send-refund-gate.md) first. Builds on the Ask list ([adr/0019](0019-ask-list.md)), the approval bundles ([adr/0021](0021-approval-bundles.md)) and the merge-readiness verdict (#267). Turn table and the places to edit for a new code in TDD §5.23; the upgrade check in upstream-sync.md.

## Context

The developer approved plans, integrations and DB applies and answered worker questions in a different screen for each kind. The Ask tab is bound to one session, so a decision in another project meant leaving the current one. A stopped task showed its state and reason code but not who had to act, so the developer asked the orchestrator "what is it waiting for" many times a day. Workers were told to write a `Recommendation:` line, but no code read it, so a question with an obvious answer still needed typing.

## Decision

1. **The page is the app-wide route `/my-turn` with a sidebar item.** The Ask tab stays. The page replaces the centre view as DESIGN.md §3 asks and draws a divided list, not cards. One row has one state and one action. The item sits first in both sidebars, the collapsed rail and the command palette, with the count of rows the page lists.
2. **The daemon decides the turn once.** `domain.LadoTaskTurnOf` reads facts that already exist: the task state and reason, a part's `WaitingReason`, the merge verdicts, open questions, DB change states, and whether the worker is gone (`domain.LadoWorkerGone`, moved out of `ladorelay` so both use it). Nothing is stored. The task card, the session line and the list read the same `turn` field, so they cannot disagree.
3. **Seven owners:** developer, worker, ci, review, other_task, account_limit and `lado` (Orchestrator is handling it: starting, verifying, retrying, applying). An unknown code is `lado`, so nothing that is not the developer's turn enters the list; the domain test fails when a code is in neither the turn table nor the "not a task reason" list.
4. **The list holds only `developer` turns,** including merge (approved, only the merge left) and attention (failed, blocked, re-approve, conflict). Leaving them out would make a task that is the developer's turn and is not listed.
5. **Each row opens the existing approval component in place:** the plan tab of `LadoTaskDialog`, `LadoIntegrationAction`, `LadoDBChangePanel`, the completion tab, `LadoAskItems`, `LadoAskNonBlocking` and `LadoApprovalBundleDock`. Approval paths, the desktop confirmation, the integration approval record and the required checks are not changed. After a decision the next row is selected.
6. **One confirmation approves several items only for an already proposed plan bundle.** Integration approvals and DB applies stay one at a time: each confirmation is bound to one commit or one SQL, and batching them needs a new confirmation kind.
7. **A recommendation is read from the note.** `domain.LadoAskRecommendation` reads the first `Recommendation:`/`권장:`/`추천:` line; `none`/`없음` means no recommendation. A `needs_input` report without the line is refused with `LADO_ASK_QUESTION_FORMAT` and a correct example. A question with a recommendation gets one button that sends it as the answer; a risk mark stays beside the button and adds no extra step. A `chat_input` question gets the button only when every visible question is single choice with exactly one option marked `(Recommended)`, `(권장)` or `(추천)`.
8. **A project that cannot be read is shown,** by name, above the list, so a missing row is not read as nothing to do.
9. **Measuring the effect reads existing records.** `GET /lado/decision-metrics` computes decision waits, project switches and status questions on request and stores nothing. `POST /lado/my-turn/handled` writes audit action `my_turn.handled` with the decision record's own id, once per decision, in the same transaction as the check; the client's text is not recorded. A decision is "handled in My turn" when the ids match, not by time.

Defaults the developer approved with the plan: merge and attention are listed; the seventh owner `lado` is added; a `needs_input` report without a recommendation line is refused; integration approvals and DB applies are not batched; there is no metrics screen, only the API and the commands in TDD §5.23; the handled mark goes to the audit log, not a separate table.

## Consequences

- A new task state or reason code needs the turn table or the "not a task reason" list, its unblock condition and copy in the ten catalogs. TDD §5.23 lists the places; the domain test and the `Record<…>` copy maps catch a missing one.
- The audit log gains about one row per decision (the issue counted a median of 32 a day). Nothing reads it as permission.
- A failed `handled` call does not undo the decision; that decision counts as handled outside My turn.
- The sidebar count reads the list often. The daemon reads each project in batches and the screen reads again only on LADO events.
- Wiring lines can be lost silently in an upstream merge: `LadoTurns` and `LadoDecisionMetrics` in `daemon/daemon.go` and `httpd/api.go`, `ladoMyTurnOperations()` in `specgen/lado_operations.go`, and the My turn items in `Sidebar.tsx`, `SidebarV2.tsx` and `CommandPalette.tsx`. upstream-sync.md lists them.

## Alternatives

- **Extend the Ask tab.** It is bound to one session; moving between projects would stay.
- **Let each screen decide the turn.** Cards and the list would drift apart.
- **Batch any selection across projects.** It would weaken the per-commit and per-SQL confirmation.
- **A deletable table for the handled mark.** It needs a migration; the audit row is bounded by the number of decisions.
- **Match handled marks by time.** Two decisions close together would be confused.
