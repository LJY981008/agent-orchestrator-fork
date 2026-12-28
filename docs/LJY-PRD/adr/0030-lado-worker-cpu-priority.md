# LADO 30. LADO's workers lower their own CPU priority: nice 10 everywhere, and on Linux a top-level `ao_lado_workers.slice` with CPUWeight=1

Date: 2026-12-28
Status: Accepted. Decided in issue #248, plan revision 1, with the developer's choice after the step-1 measurement (option A). Design in TDD §5.20, §1.2, §4.2 and §10; the measurements in [work-history/2026-12-28-lado-worker-cpu-priority.md](../../work-history/2026-12-28-lado-worker-cpu-priority.md); the upgrade check in upstream-sync.md.

## Context

LADO runs several workers at once, and each runs builds, tests and dev servers. When they fill the CPU the desktop app, the browser and the terminal stop answering. The workers are started by two kinds of parent: the detached chat host (`persistenthost.RunCommand`, every chat driver) and the terminal supervisor (`ao agent-process supervise`, Claude Code and Codex in a terminal and the AO reviewer). Nothing lowered their priority.

The step-1 measurement on the developer's PC (20 cores, cgroup v2, systemd 255, the cpu controller delegated to the user manager) found where the processes really sit: the Electron app and the daemon are in different scopes of `app.slice`, gnome-shell in `session.slice`. With 8 busy loops on each side pinned to the same 4 cores, the screen side's share was:

| Worker side | Same scope | `session.slice` ↔ `app.slice` | `app.slice` scope ↔ `app.slice` service |
|---|---|---|---|
| As today (nice 0) | 50.7% | 64.3% | 50.6% |
| nice 10 | 89.8% | 64.3% | 50.3% |
| `background.slice` scope + nice 10 | 61.3% | 74.7% | 62.4% |
| Top-level slice, CPUWeight=1, + nice 10 | 98.3% | 99.0% | 98.0% |

nice only counts between processes of one cgroup, so it does nothing once the screen and the worker are in different units, as they are today. `background.slice` (weight 30) stayed below the plan's 70%: CFS spreads a group's weight over the CPUs where it has load, and `app.slice`, busy on all 20 cores with Chrome and other programs, keeps much less than its 100 on the 4 cores the worker fills. A slice beside `app.slice` and `session.slice` does not suffer this.

## Decision

- **The parent lowers itself before it starts the agent.** `ladopriority.ApplyFromEnv` runs first in `RunCommand`, before `cfg.Env` is built, and first in the supervise command, before the child is made. The agent and everything it runs inherit the priority; nothing is lowered from outside after the start, which would miss what was spawned in between, and no command wraps the agent, whose absence would stop the worker from starting.
- **A mark in the environment says which parent lowers itself.** `domain.LadoLowPriorityEnv` (`AO_LADO_LOW_PRIORITY=1`). The parent reads it and unsets it, so the agent and its children, a test daemon a worker starts among them, never see it and only inherit the priority.
- **Unix: nice 10 for the process group.** `setpriority(PRIO_PGRP, 0, 10)`: Linux's `PRIO_PROCESS` affects only the calling thread, which a Go process does not control. A nice already at 10 or above is left alone. Linux's `getpriority` returns `20 - nice` and is converted before comparing. macOS uses the same call.
- **Linux: a scope in the top-level `ao_lado_workers.slice`, CPUWeight=1.** The parent moves its own PID with `busctl --user call ... StartTransientUnit`: first the slice (`CPUWeight=1`; an earlier worker's slice answers "already loaded" and is reused, its weight checked), then `ao-lado-worker-<pid>-<ns>.scope` with `Slice=ao_lado_workers.slice` and `CollectMode=inactive-or-failed`. The move is asynchronous, so the parent waits until `/proc/self/cgroup` shows the slice. The calls and the wait together are bounded by 2 seconds (a chat host must be up within 10). The name has no `-`, since systemd reads one as a parent slice. Weight 1 is the lowest systemd takes short of `idle`, so a worker still progresses while the screen is busy; when the screen is idle the worker gets every free core, since a weight only divides time under contention.
- **Windows: `BELOW_NORMAL_PRIORITY_CLASS`.** Children inherit the class; no administrator right is needed.
- **A failure never stops the start.** `ApplyFromEnv` returns one line, never an error. A missing bus, cgroup v1, `busctl` absent or a move that times out leave nice 10 applied and say why. The chat host writes the line to its `adapter.log`; the supervisor writes only a failure to stderr, since the terminal is the worker's.
- **Only sessions LADO starts are marked.** `applyLadoSetupHome`, which every start passes, first removes the mark and then sets it only for `domain.IsLadoWorkerClientRequestID` sessions when the setting is on: plan, execution, part, integration and part-review workers, and the plan-review, completion-check, knowledge and self-analysis sessions that share the prefix. None of them is a screen a person waits on. An ordinary, orchestrator or automation session never has it, even when the project env sets it. The AO reviewer removes it first too and sets it only when the reviewed session is a LADO worker, since the existing `LadoReviewerEnv` knows only the project. The daemon removes the mark from its own environment when it wires the setting, because `processenv.Merge` merges the daemon's environment into every session's.
- **One switch, on by default.** `lowerWorkerPriority` in the dispatch settings (LADO migration `0047_lado_lower_worker_priority.sql`, `DEFAULT 1`), shown in Settings → Runs. A PUT without the field keeps the stored value, so an older screen cannot turn it off. A change takes effect for workers that start afterwards: a lowered nice cannot be raised again without an administrator right.
- **What the daemon runs itself is not lowered.** LADO verify commands and preview servers are not a worker's descendants, and the issue asked not to change the daemon.

## Why no CLAUDE.md exception

The slice and the scopes are transient units. systemd keeps their definition under `/run/user/<uid>/systemd/transient/`, a tmpfs it owns and clears at logout, and AO writes no file and keeps no state outside `~/.ao`. A scope ends when its last process does; the slice stays loaded, empty, until the user session ends. The `~/.ao` rule in CLAUDE.md is about files AO writes, so it gains no exception.

## Consequences

- **A build daemon stays low.** A Gradle or Kotlin daemon a worker starts keeps the worker's nice and cgroup, and another session that reuses it builds slowly too. Turn the setting off if that hurts.
- **The terminal's shell stays at nice 10.** The supervisor lowers its whole process group, the window's `sh` included, so after the agent ends that shell stays low. Only LADO workers' windows are affected.
- **Whoever starts a marked parent must give it its own process group.** `PRIO_PGRP` lowers every process in the caller's group. The daemon starts the chat host with `Setsid` and the supervisor runs in its own terminal pane, so only they and their children are lowered. A script or test harness that starts a marked `ao-chat-host` or `ao agent-process supervise` in its own group lowers itself and everything it starts later; the first end-check attempt did this and was discarded (work-history).
- **One more pool host.** A marked and an unmarked session never share a chat pool host (the pool key hashes the host's environment, the mark included; `TestLadoSessionsDoNotShareAClaudeHost` checks it), so there may be one more host process. Mixing them would slow ordinary sessions.
- **A worker on a busy desktop is slow.** With the screen filling the same cores a marked worker gets about 0.04–0.08 cores of 4. A test with a short timeout may hit it: in the end check `go test ./internal/service/ladoqueue/` took 529 s instead of 46 s while the screen side filled the same 4 cores, no timeout but 85% of Go's 10-minute default (work-history). The weight yields to every other process of the user, not only the screen: in the end check's first idle run the PC was full of other sessions' builds (load average 46 on 20 cores) and a marked worker got 60–92% of what an unmarked one did; on a quiet PC the second run gave 95.6–100%. The setting turns it off.
- **In the terminal only supervised starts apply it.** There the priority is applied by `ao agent-process supervise`, which wraps an agent only when `runsSupervised` holds (Claude Code and Codex, the agents LADO workers run) and wraps a reviewer only when its spec has a `LaunchID`. Another terminal agent, or a reviewer terminal without a `LaunchID`, gets the mark in its environment but nothing reads it, so it runs at the normal priority. Every chat start passes `persistenthost.RunCommand` and is covered.
- **Windows is not measured.** The PC that measured has no Windows; the CPU share there is untested and the Windows CI job does not run `./internal/ladopriority/` (it is outside this change's paths). The vets for windows and darwin pass.
- **Hook lines can be lost silently.** The two `ApplyFromEnv` calls and the daemon's `wireLadoLowPriority` line are in upstream files. Without them everything builds and the feature is off; the daemon line has a wiring test (`TestDaemonWiresTheLadoWorkerPriority`), and upstream-sync.md lists all three.

## Alternatives

- **nice only.** No effect between cgroups, which is the real placement (64.3% and 50.3% in the measurement).
- **A scope in `background.slice`.** The plan's first choice; 61–75%, below the 70% it required, for the dilution above.
- **`CPUWeight=idle` on the top-level slice.** 99.2–99.5%, a little more, but an idle group gets time only when nothing else wants it, so a worker could stop for minutes on a busy desktop. Weight 1 keeps it moving.
- **`CPUWeight=idle` on the scope inside `background.slice`.** No effect (63.7% in a 5-second trial): a weight only competes with its siblings.
- **Wrap the agent in `systemd-run` or `nice`.** A missing command would stop the worker from starting, and the wrapper's own children would need the same care.
- **Let the person choose a degree.** nice, weights and Windows classes mean different things; the issue asked for on/off.
