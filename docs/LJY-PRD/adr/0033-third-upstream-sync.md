# LADO 33. The third upstream sync keeps the LADO guards on Chat sessions that carry a LADO mark, keeps LADO's own spawn defaults, and meets upstream's new lint rules by changing LADO code

Date: 2026-12-29
Status: Accepted. Decided in issue #251, plan revision 1. Follows the sync procedure of [adr/0018](0018-upstream-sync.md) and keeps every decision of the second sync (#214). Design in TDD §1.2 "After the third upstream sync (#251)"; the per-commit decisions in [upstream-overlap.md](../upstream-overlap.md) §6; the record, shared file lists and check table in `docs/LJY-PRD/upstream-sync.md`.

## Context

#251 merged upstream `ba67de7e3d` (common ancestor `95c23fa329`, 814 commits) in one merge commit. Most of it merged cleanly or with conflicts the sync procedure resolves line by line. Four changes needed a decision, because taking them as they are would turn LADO behaviour off without failing a build or a unit test:

1. **Chat sessions lost their hooks** (#12045). Upstream installs only `PreToolUse` `^Artifact$` for a Chat (ACP) launch. Every LADO guard runs as an `ao hook`: the worker's path and push guard, the read-only automation guard, the orchestrator's command guard, the permission request answer and the recheck block. A LADO session started in Chat would run with none of them.
2. **Spawn takes app-wide defaults** (#11698, #11664). Upstream fills a new session's permission mode and model from app settings. A LADO session's permission (#164) and stage model (#103) come from its plan; an empty stage model means the agent's own default.
3. **A new reader of the orchestrator mode** (`LoadOrchestratorMode`) and a goroutine that restarts V2 orchestrators after start. The fork pins V1 (#214).
4. **Upstream's lint now blocks.** The design lint lost `--warn-only` (#12962), and depguard forbids a service importing the store or an adapter.

## Decision

- **Restore the guard hooks only where a guard reads something.** `ladoChatHooks` (`adapters/agent/claudecode/lado_chat_hooks.go`) replaces `claudeChatHooks` in one line of `hooks.go`. A launch whose environment has one of the five LADO marks (`AO_LADO_PLAN_WORKER`, `AO_LADO_WORKER`, `AO_LADO_READONLY_AUTOMATION`, `AO_LADO_WORKER_AUTOMATION`, `AO_LADO_ORCHESTRATOR`) at `1` gets the matcherless `PreToolUse` and `PermissionRequest`; one with the recheck file also gets `SessionStart`. Other Chat sessions keep upstream's shorter list. The event list stays upstream's Chat list; only the commands of those entries are filled in, from the TUI hooks.
- **A LADO-made session skips the app-wide defaults.** `ladoMadeSpawn` (client request id `lado:`) guards both upstream calls in spawn.
- **`LoadOrchestratorMode` answers V1 too.** The restart goroutine is taken and never runs.
- **New input and start paths go through the gate.** Switch-and-continue (#11994), Codex goals (#11232), the prepared task agent (#11816) and the resume-after-quit sweep (#10008) now ask the LADO gate first; the desktop's direct-session list names the two new conversation routes. Other new paths were checked to pass the existing gates and are listed in upstream-sync.md.
- **Meet the lint by changing LADO code.** Raw buttons became `Pressable`, direct `lucide-react` imports became `@/components/app-icons`, and the design lint baseline only went down. Depguard is met by injection: the chat approval replay mark moved to `ports`, and `ladosetup` and `ladotask` take `Deps.AOHooks` and `Deps.IssueNotFound` from the daemon. No exception was added to `.golangci.yml` or the lint configuration.
- **Take what LADO does not depend on.** Bot retirement (#10732; no bot rows existed), MCP over HTTP (#12048; refusals pinned equal to stdio), the daemon that outlives the app (#12756, #12829; human input without the desktop signature is refused and audited), the workflows `ci-main-broken`, `launch-benchmark` and `security-audit`. Upstream's attachment `.gitignore` replaced the fork's `lado_ignore.go`.
- **Leave out dependabot.** `.github/dependabot.yml` would open dependency PRs on the fork every week.

## Consequences

- **The Chat hook line is a silent failure point.** If upstream changes `GetAgentHooks` again and the line is lost, LADO Chat sessions run unguarded while everything builds. `TestChatLaunchInstallsLadoGuardHooksForEveryLadoSession` and `TestLadoGuardHooksSurviveChatStartsAndBorrowingSubagents` check it, and the next sync checks the Chat branch first.
- **A LADO session never inherits a setting a person picked for their own sessions**, including bypass permissions.
- **The app can be closed with the daemon running, but nobody can then speak for the human to a LADO worker.** That is the intended effect of the desktop signature (#143).
- **The design lint blocks LADO screens like any other.** New LADO UI must use `components/ui` and `app-icons` from the start.
- **Questions #214 left open stay open**: LADO under orchestrator V2, and subagents in LADO projects.

## Alternatives

- **Restore every Chat hook for every session.** Simplest, but every non-LADO Chat session would pay the start cost upstream removed.
- **Mark LADO-made sessions in the settings layer instead of spawn.** The defaults are read in spawn; a mark elsewhere would need a second check there anyway.
- **Keep `--warn-only` and add depguard exceptions in the fork.** Each sync would have to carry and re-check those exceptions, and the lint would stop catching new LADO code.
- **Take dependabot and close its PRs.** Noise on every week's PR list for no benefit; security advisories still arrive through `security-audit`.
