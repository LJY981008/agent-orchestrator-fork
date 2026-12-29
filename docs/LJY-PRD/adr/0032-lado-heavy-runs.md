# LADO 32. A LADO execution worker gets a CPU cap, and its heavy builds and tests take computer-wide turns held by OS file locks

Date: 2026-12-28
Status: Accepted. Decided in issue #257, plan revision 2, after the step-6 measurement of each tool. Builds on [0030](0030-lado-worker-cpu-priority.md) (#248). Design in TDD §5.22, §1.2, §4.2, §4.5, §5.3, §5.7, §5.17, §10 and §13; the measurements in [work-history/2026-12-28-lado-heavy-runs.md](../../work-history/2026-12-28-lado-heavy-runs.md); the upgrade check in upstream-sync.md.

## Context

#248 lowered the workers' priority, so the screen stays usable, but it does not stop the workers from fighting each other. Each one runs `./gradlew build`, `go test ./...` or `npx vitest run`, and every tool sizes its parallelism from the cores it sees: four workers on a 20-core PC each start 10–20 compilers or test JVMs, the run queue holds a hundred tasks, every run gets slower than it would alone and the memory fills. Workers also run the full suite after every edit, or copy the repository to run two suites side by side.

The step-6 measurement (20 cores, cgroup v2, systemd 255, each case pinned to 4 cores) found:

- A scope's `CPUQuota` (`cpu.max`) bound every tool to the cap: Gradle, Go, vitest and Playwright used 1.94–1.99 cores under a cap of 2, whatever their own settings asked for.
- Only two tool variables helped beyond that: `-Dorg.gradle.workers.max` in `GRADLE_OPTS` (it also binds a build attached to a Gradle daemon already running outside the scope, which `CPUQuota` cannot reach) and `GOMAXPROCS` (Windows and macOS have no cgroup the Go runtime reads).
- `VITEST_MAX_WORKERS` overrides a project's `fileParallelism: false` and makes a serial suite parallel; Playwright has no variable for its worker count; cargo was not measured.

## Decision

- **A CPU cap per execution worker.** The dispatch setting `workerCpuLimit` (`-1` automatic, `0` off, `1..64` cores; automatic is `cpus/5` cut to 2..8 and never above `cpus`, so 4 on 20 cores). `applyLadoSetupHome` marks a LADO execution worker (single, part, merge, resolve and integration; `domain.IsLadoRunClientRequestID`) with `AO_LADO_CPU_LIMIT=<cores>` and adds the two tool variables, keeping a value the project or the daemon already gives when it is at or below the cap. Plan, review, check and knowledge sessions are read-only and get no cap.
- **The parent applies the cap to itself, as #248's priority.** `ladopriority.ApplyFromEnv`, the call #248 put first in the chat host and in `ao agent-process supervise`, reads and unsets `AO_LADO_CPU_LIMIT`. On Linux it adds `CPUQuotaPerSecUSec` to the scope it already creates (`cpu.max` `N*100000 100000`); with the priority off it creates a scope with no `Slice=`, which systemd puts in `app.slice`, so the cap does not need the priority. On Windows the process puts itself in a job object with a hard CPU rate (`N/cpus` of the machine). macOS has neither; the tool variables are all it gets. A failure is a line in the note, never a failed start.
- **Heavy runs take turns across the computer.** The dispatch setting `maxHeavyRuns` (`-1` automatic, `0` off, `1..8`; automatic is `cpus/10` cut to 1..4, so 2 on 20 cores). A heavy run is a full build, a full test run, container or integration tests (a rule table per known tool in `ladoheavy.Heavy`), and a command of the plan's `test_commands` that is not a narrow run of a known tool. The worker runs it as `ao lado heavy -- <command>`, which waits for one of the turns and then runs the command with its input, output, signals and exit code passed through.
- **The turns are OS file locks, not daemon state.** `<data>/lado/heavy/` holds `policy.json` (`{"maxRuns":N}`, written by the daemon), `slots/slot-N` lock files (never deleted), `tickets/<20-digit time>-<pid>` (the line, oldest live ticket first; an unlocked ticket older than 5 seconds is dead), `waited/<session>` (wait records) and `errors.log` (1 MiB). A holder that dies in any way releases its lock with it, and a daemon restart changes nothing. `datadirlock` already works this way on the three OSes. Only the first three words of the command, none of its options or values, are written: an argument may be a secret.
- **The hook refuses, it does not wait.** A Claude Code hook has 30 seconds and holds no process that could keep a turn, and a hook that rewrites a command can raise a new permission question. So the execution worker's command hook (`answerLadoPushGuard`, on PreToolUse and PermissionRequest, after its push check; one refusal per event) refuses a heavy command of a marked session (`AO_LADO_HEAVY`, the plan's `test_commands` as JSON) unless `ao lado heavy --` stands right before it, and asks for `run_in_background: true` and `timeout: 7200000`, since a foreground command ends at 10 minutes. `timeout 600 ao lado heavy -- …` is refused for `ao lado heavy -- timeout 600 …`, so the wait does not count. A line it cannot read, an unreadable policy and turns that are off pass silently. Inside a turn the command's children get `AO_LADO_HEAVY_TURN=1` and never wait again.
- **The other guards and the routine allow list see the inner command.** Allowing `ao lado heavy --` as such would let any command through, so the push, issue and automation guards and `ladoroutine` all judge what it wraps.
- **The worker is told and watched accordingly.** Every execution worker's prompt carries a section on builds and tests: narrow runs while working, the full build and every `test_commands` entry once before the pull request (by the integration worker for parts), the cap, and the `ao lado heavy` forms. The worker watch does not take a worker that waits for or holds a turn for stalled, and the run deadline moves by the time the worker waited (overlapping waits count once).
- **The daemon keeps the policy file.** It writes `policy.json` from the setting when the watch starts and on every watch pass, and prunes the records of runs gone for 7 days. A change of the number applies to the next heavy run of running workers; a change of the cap applies to workers that start afterwards, like #248.

## Why no CLAUDE.md exception

Everything the turns need is under `<data>/lado/heavy/`, inside `~/.ao`. The cap rides on #248's transient scope (a property more on the same unit, or a scope of its own when the priority is off), which systemd keeps in its tmpfs and drops with the last process, and on a Windows job object, which lives only as long as its processes. AO writes no file outside `~/.ao`.

## Consequences

- **A worker alone is slower.** The automatic cap holds one worker's full build to 4 cores on 20 even when nothing else runs. The setting raises or turns it off.
- **vitest under the Linux cap uses less than the cap.** Node reads `cpu.max`, and vitest's default of `availableParallelism() - 1` gives one worker under a cap of 2.
- **A build in a Gradle daemon outside the scope is not capped by `CPUQuota`.** Only `org.gradle.workers.max` binds it.
- **Playwright's worker count does not drop.** The OS cap binds its CPU only.
- **Codex workers keep the turns by the prompt only.** The Codex hooks LADO installs have no event before a command runs; adding one means changing upstream's `adapters/agent/codex/hooks.go`. The cap applies to Codex the same way.
- **A wait and a run longer than 2 hours together are cut by Claude.** The worker queues again; raise the number if it happens often.
- **A wrapped command may ask once more.** A project rule that allows only `./gradlew …` does not match `ao lado heavy -- ./gradlew …`; LADO's routine allow list does.
- **A full build hidden in a script escapes the hook** unless the plan lists the script in `test_commands`; the cap still holds it.
- **Data folders are separate computers.** A test daemon with its own data folder counts its own turns.
- **LADO's own verify commands do not take turns.** They run in the daemon, which the issue asked not to change.
- **Windows and macOS are not measured.** The Windows job object and the macOS variables-only path are covered by unit tests; the Windows JVM and Node do not read a job's CPU rate as a core count, so there the variables are what sets the tools' parallelism.
- **Hook lines can be lost silently.** `wireLadoHeavy` in `daemon/daemon.go`, the hook comment in `cli/hooks.go` (the guard rides on `answerLadoPushGuard`) and the `manager.go` fields; without the daemon line everything builds and workers run uncapped and without turns. `TestLadoDaemonWiresTheHeavyRuns` checks the lines, and upstream-sync.md lists them.

## Alternatives

- **Pin each worker to cores (`AllowedCPUs`).** Two workers pinned to the same cores leave others idle; `CPUQuota` lets the scheduler place the time.
- **Tool variables only.** Many tools have none (Playwright), some override project settings (`VITEST_MAX_WORKERS`), and none binds what a tool spawns on its own.
- **Wait inside the hook.** The hook's 30 seconds and no process to hold the turn.
- **A `PATH` shim for the build tools.** Misses `./gradlew` and every command called by path.
- **Turns held by the daemon.** A daemon restart or crash would lose or strand them; a file lock is released by the OS with its holder.
- **`GOFLAGS=-p`, `MAKEFLAGS`, `JAVA_TOOL_OPTIONS`, `CARGO_BUILD_JOBS`.** `-p` follows `GOMAXPROCS` and did less; `MAKEFLAGS` can make a serial build parallel; `JAVA_TOOL_OPTIONS` prints a line on stderr and changes output; cargo was not measured.
