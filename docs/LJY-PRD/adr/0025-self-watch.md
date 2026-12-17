# LADO 25. Self-watch: LADO collects its own failures, a read-only session analyses them and they become issues of the fork, off by default and on for one project only

Date: 2026-12-17
Status: Accepted. Decided in issue #170, plan revision 2. Design in TDD §5.15 (with §1.2, §4.2 and §13); the upgrade check in upstream-sync.md row 81.

## Context

AO and LADO fail in ways the developer only notices by chance: a repeated WARN in `daemon.log`, a plan worker or critic that failed, a CI check that passed on a rerun of the same commit, a worker stuck on a hook refusal or a usage limit, a failed automation run. #173 was such an issue, written by hand after reading the log. Log watch (#87) already turns a project's Docker logs into issues, but it reads containers, files an issue right after a 60 s window and has no step that reads the code. What was missing is LADO watching itself and writing an issue that already names a likely cause, without taking any decision the developer makes today.

## Decision

**Five sources, one incident per fingerprint, a read-only analysis session, then an issue and a card in the fork.**

- **Sources** (each can be turned off): `daemon_log` (the daemon's logger and the default logger at WARN or above, and `http request` records with status ≥ 500), `lado_failure` (plan worker and critic failures but a developer's cancel, `execution.timed_out`, `part.failed`), `ci_flake` (the same PR, check name and commit of an open PR going from failed to passed), `worker_report` (stuck and needs-input reports whose note names a refusal or a limit, account limits, stalls) and `automation` (failed runs).
- **The daemon log is read at the handler, not from the file.** A `ladoselfwatch.Tap` wraps the daemon's slog handler right after `newDaemonLogger`, so the file's rotation and text never need parsing, and it passes records on only when the inner handler is enabled, so `AO_LOG_LEVEL` is unchanged. The default logger is set (`installLadoSelfWatchDefault`) to the Tap over an INFO floor over the daemon's handler, before the daemon's logger is wrapped, so a record passes the Tap once; Go's own default handler cannot be the inner one, since `SetDefault` routes the `log` package into it. Shutdown restores `slog.Default`, `log.Writer` and `log.Flags`. Self-watch's own records carry `domain.LadoSelfWatchLogKey` and are never counted.
- **Incidents.** Events are grouped by log watch's fingerprint functions (reused, not its table or handler) into `lado_self_incidents`. An incident is queued for analysis once a cycle reaches `errorMinCount` (3) errors or `warnMinCount` (20) warnings.
- **The analysis session is a read-only LADO session** like a gardener: client request id `lado:selfwatch/<incident>/<attempt>`, the gate's grant only for an attempt LADO started (`LADO_SELF_ANALYST_REQUIRED`), the env mark `AO_LADO_PLAN_WORKER=1` with `AO_LADO_SELF_ANALYST`, its hook branch, its own standing instructions, and it is left out of runs, usage and the Ask list. It runs at the rules' ceiling mode with the plan stage's model; read-only comes from the mark and Chat's read-only start, not from the mode. It reports with `ao lado selfwatch report --incident <id>`: cause candidates with file:line evidence, impact, how to confirm, `duplicate_of`, `upstream_candidate`.
- **Filing.** A report makes an issue in the self-watch settings' repository and a LADO card (`ladotask.CreateFromSelfWatch`, `lado_tasks.source` left `''`; the incident row links the task). A duplicate of an open LADO task or of an open issue without a card is linked, never commented on (a comment after a plan approval revokes it). `[upstream 후보]` marks a report that thinks the cause is upstream's; nothing is sent upstream. With `autoPlan` on, the card's plan is requested; planning and integration approval stay the developer's.
- **Caps.** At most `dailyIssueCap` issues (3), `analysisDailyCap` analyses (3) and `autoPlanDailyCap` plan requests (2) a day, two attempts per incident, `analysisTimeoutMinutes` (30) per attempt, one analysis at a time. Two failed analyses file an issue with the evidence only. A capped incident waits as `held`.
- **Redaction.** Before an issue leaves, its title and body lose tokens, e-mail and IP addresses (log watch's `Redact`), every remote's host and owner but the issue repository's, other projects' ids, names and paths, the home folder and the developer's `redactTerms`.
- **One project, off by default.** The daemon log belongs to no project; two projects with it on would file the same incident twice. A partial unique index and 409 `LADO_SELF_WATCH_TAKEN` keep it to one, and LADO mode off stops collection.

## Alternatives

- **Tail `daemon.log`.** Rotation at 16 MiB, re-parsing text and the deferred start would all need handling, and the record's level and attributes are already at hand in the handler. Rejected.
- **Reuse log watch's table and `IncidentHandler`.** It files an issue right after its window, with no analysis step, and its board marks would show self-watch cards as Docker log incidents. Only its functions are reused.
- **A new `lado_tasks.source` value.** The CHECK is `('', 'log')`; a new value needs a table rebuild, and `log` would show the wrong board mark. The incident row links the task instead.
- **Analyse with #125's `RunLadoBackgroundTask`.** It is a call without tools, so it cannot read the code. A session is needed.
- **Read verification fails and review findings.** Those are #125's material and ordinary CI failures #126's; reading them too would send the same problem two ways. Self-watch reads only the same-commit CI transition.

## Consequences and limits

- Default-logger lines now also land in `daemon.log`, unlike upstream. If that becomes a problem, the Tap can stay while the output goes back to stderr.
- `pr_checks` keeps one row per check, so a flake is seen in memory; one across a daemon restart is missed. A probe cursor re-reads its boundary, so one row may count twice after a restart.
- The same LADO failure can show as a daemon log WARN and as a probe event, making two incidents; a second analysis that picks the first issue as `duplicate_of` links them.
- An incident linked to an issue without a card opens no new cycle when that issue closes. Recurrence there is a follow-up.
- Follow-ups: a manual "report a problem", a board badge for self-watch cards, `desktop.log`, `hooks.log` and relay failures as sources (`lado_relays` has no failure time), log watch beyond Docker, and a token-based analysis cost cap.
- The migration took LADO's reserved number 0036 while 0035 (#106) is still unmerged, so the LADO migration ledger has a gap until #106 lands.
