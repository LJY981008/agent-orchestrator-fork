# LADO 23. Completion check: a separate read-only judge decides whether a worker's done meets the plan, observed first and enforced only on the developer's word

Date: 2026-12-16
Status: Accepted. Decided in issue #122, plan revision 2. Design in TDD §5.14 (with §5.1, §5.4, §5.9 and §8); the routes in TDD §13; the judge's hook in HARNESS §6.

## Context

A LADO worker reports done itself, and LADO's verification starts only from its PR (CI, check commands, changed paths, review). A worker that did part of the plan and said it was done ("agentic laziness") was found only after the PR, one round trip late. Claude Code's `/goal` lets a model other than the worker judge a completion condition at every turn's end, but upstream exposes it only as a built-in command of Claude Code chats, Codex's `thread/goal/*` events are ignored (`codexappserver/normalize.go`), and neither fits LADO's stage models (#103) or per-session cost. AO has no completion check of its own; its report coordinator (`service/report/coordinator.go`) batches reports to the orchestrator and judges nothing.

## Decision

**A LADO-side judge session per done report, in three modes, observe by default.**

- **Conditions.** From the approved plan (`domain.LadoCompletionConditions`): `W1` (every change committed on the recorded head), `S<n>` (a step), `A<n>` (an acceptance criterion), `T<n>` (a test command). A single or an integration execution is judged against all of them (an integration against the whole task's result from `DispatchBaseSHA`); a part, only when the settings' `Parts` is on, against `W1` and its own steps.
- **The daemon records the facts.** When a check starts, the daemon reads the worker's folder: each repository's HEAD and its uncommitted and untracked paths, by ladoverify's `WorktreeCheck` rule (`.husky/_` included). A part's check is made by the dispatcher before it stops the worker (`followPart`, ahead of `stopFinished`, with the branch tip). The judge never reads its own folder as the work: it reads the recorded heads through the shared object store (`git diff`, `git show <head>:<path>`) and judges `W1` from the recorded paths, `T<n>` from the worker's done note.
- **The judge is a read-only LADO session**, like a critic or a knowledge gardener: client request id `lado:judge/<check>/<attempt>`, its own hash, the marks `AO_LADO_PLAN_WORKER=1` and `AO_LADO_COMPLETION_JUDGE=1`, a hook that allows reads and the one submit command (`ao lado completion submit --check <id>` with a here-document), the gate's grant only while that check is judging that attempt, Codex's read-only sandbox, and a standing section (`judgeSection`) that replaces AO's worker role. Its model is the stage `completion` (#103), which runs the plan workers' harness and inherits the critic's value (`critic_stage`). It is stopped after its verdict and after a failed attempt; 20 minutes, its session ending or staying quiet after a reminder fail an attempt, and two failed attempts end the check as `judge_failed`.
- **Modes** (`lado_completion_settings`, one row): `off` judges nothing; `observe` (the default) judges and records only; `enforce` sends an incomplete verdict's missing conditions back to the worker as the daemon, holds the part merge (with `Parts`) and adds the verification item `completion`, which keeps the integration approval waiting until a check of the newest done passes on a head the PR holds — from the run's start, so an enforced run waits as `completion_pending` before its done report or its check exists.
- **A check's mode is the run's.** A run is enforced only when the mode is `enforce`, it started at or after `ModeSince`, it is no multi-repository run (#64) and, for a part, `Parts` is on (`domain.LadoCompletionEnforced`). Switching to enforce never changes a running run; lowering the mode, restarting enforce after the run began or turning `Parts` off releases it: a passing gate stays the same pass (its verification hash and approval stay), any other passes as `completion_released`.
- **Escalation to a human.** In enforce, the same missing conditions three verdicts in a row (`same_reason`), `MaxChecks` verdicts (1-10, default 5) since the last escalation (`max_checks`) or a judge that failed twice (`judge_failed`) escalate the check: the alert `completion_escalated`, the verification item fails, and the part or the approval waits. The developer can then accept the work, lower the mode, or let the worker report done again, which is judged anew.
- **People decide what weakens the gate.** Accepting a check (`completion.accept`) and every settings change (`completion.settings`) need the desktop app's presence proof ([ADR 0002](0002-human-presence-approval-channel.md)). A rating (agree, disagree) only feeds the statistics and needs none, but a request from a session is refused.
- **The switch to enforce is the developer's.** Settings › Runs shows the observation stats (checks, results, ratings, judge time, cost); after 14 days of observe LADO tells the orchestrator once per `ModeSince`. Nothing changes the mode by itself.

## Alternatives

- **`/goal` or a Stop hook.** Claude-only, outside the stage models and the per-session cost, and a hook in the worker's own session judges with the worker's context. Rejected.
- **Enforce by default.** A judge that is wrong holds merges and approvals from the first day. Observe first gives the developer the numbers (how often it is wrong, what it costs) before it can hold anything.
- **Judge every part by default.** Every part would wait for a judge on the critical path. Parts are judged only when `Parts` is on; the integration check judges the whole result anyway.
- **Let the judge run the tests.** It would need write access and the network, the very thing that keeps it read-only. It judges `T<n>` from the worker's note, and the verification loop still runs the check commands.

## Consequences and limits

- The submit route trusts the calling session as the critic's does: the session must be the check's recorded judge (or the judge of that attempt's committed client request). A worker able to forge a judge's session could forge a verdict, as it could a critic's; the integration approval stays a person's.
- Multi-repository runs are always observed in this version: their checks record each repository's head, but no part gate or verification item holds them. Per-repository enforcement is a follow-up.
- After a passing check, review fixes on top of the checked head keep the item passing (the checked head is an ancestor of the PR head); they are not judged again.
- A held part's branch can move past the tip its passing check judged (`completion_stale`). No new check comes without a new done report, so LADO asks the running worker once per check to report done again, and a worker that ended in that state fails the attempt; the merge never takes a tip no check judged.
- A daemon restart between a part's done and its merge merges a `Done` part without comparing the branch tip with the checked head.
- The new 500 codes (`LADO_COMPLETION_LOAD_FAILED`, `LADO_COMPLETION_SAVE_FAILED`) are not in sentryobs' safe list yet; their Sentry events lose the code until a follow-up adds them.
