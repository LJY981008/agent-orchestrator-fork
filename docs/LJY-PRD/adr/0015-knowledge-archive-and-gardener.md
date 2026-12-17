# LADO 15. Archive, merge and a gardener keep the project knowledge current

Date: 2026-12-02
Status: Accepted. Decided in issue #113, plan revision 1, approved 2026-12-02. Extends the project knowledge store ([adr/0010](0010-project-knowledge-store.md)), plan workers' read-only sessions ([adr/0007](0007-plan-workers.md)) and the stage models of #103. Design in TDD §5.1. Amended by issue #188 (plan revision 1): holds after an unresolved run, a stepwise index, a share-based stale threshold and a gardener stage; see "Holds, the index and the gardener stage (#188)" below.

## Context

Knowledge notes only piled up. A session could write or update a note, but nothing removed, archived or merged one, and each LADO run's parts wrote their own "map of part X" note, so one area had as many notes as tasks had touched it. On 2026-12-02 one project had 500 notes, the store's limit, and could write no new note; another had 209 and this repository 111. The index a session reads is cut at 16 KiB, so in a large project most notes never reached a worker, and older notes pushed newer ones out. Notes marked "확인 필요" (their sources changed on the base branch) stayed marked: nobody checked or fixed them.

## Decision

- **Archive instead of delete.** `ao lado knowledge archive --note <slug> --base <n> [--superseded-by <slug>]`, with one paragraph of reason (1 to 500 characters) on stdin, moves `notes/<slug>.md` to `archive/<slug>.r<revision>.md`, drops its record from `notes.json` and appends `{slug, revision, archivedAt, archivedBy, reason, supersededBy}` to `.lado/archive.json` (audit `knowledge.archived`). The revision in the file name keeps every archived copy of a slug. Only `notes/` is read as notes, so an archived note leaves the index and the 500 limit at once. `restore --note <slug> --base <archived revision>` brings a copy back as the next revision after the slug's highest archived one, refused while `notes/` holds that slug (`LADO_KNOWLEDGE_EXISTS`); the owner can restore from the app's knowledge card (`POST …/knowledge/archive/{slug}/restore`, actor `api`). A new note of an archived slug also starts after the archived revisions, so revisions never repeat.
- **Merge in one step.** `merge --into <slug> [--base <n>] --from <slug>@<n>…` (1 to 20 `--from`) writes the merged note from stdin and archives each `--from` note with `supersededBy` = the merged note, under one project lock. Every revision, the limit after the merge and every archive name are checked before anything is written; a failed file move undoes the moves already made and the merged note (audit `knowledge.merged`). One stale `--from` changes nothing.
- **Confirm by the base branch.** `confirm --note <slug> --base <n>` rewrites the note's sources with the blobs the base ref has and its commit with the base tip, the only values that clear "확인 필요". A source missing on the base ref is refused (`LADO_KNOWLEDGE_INVALID_NOTE`: fix or archive the note). Where LADO cannot compare, a workspace project or a failing git call, confirm is `LADO_KNOWLEDGE_UNCHECKABLE` (409).
- **Same write rules for every command.** Each command runs as the session in `AO_SESSION_ID`, checks `--base` under the project lock (`LADO_KNOWLEDGE_CHANGED` with `details.currentRevision` and `details.slug`), refuses a plan critic (`LADO_KNOWLEDGE_READ_ONLY`) and never writes over a file it cannot read. The grammar is defined once, in `domain/lado_knowledge_garden.go` (`LadoKnowledgeCommandHeads`, `…Usage`, `…Example`, `…Matches`): the CLI flags, the hooks and the examples every instruction shows all come from it, and a cross test feeds every command block the instructions render into the hooks.
- **Retention.** An archive or merge purges archived copies older than 180 days and the oldest beyond 1000 a project (audit `knowledge.archive_purged`, actor `lado`). `archive.json` has its own 8 MiB read limit (1000 entries × 500-character reasons ≈ 2 MB), and `index.md` ends with a `## 보관 (archive)` section (slug, revision, replacing note, reason).
- **Fewer notes from the start.** Every writing role's knowledge section says to look for a note on the same area in the index and `index.md` first and update it with `--base`. Orchestrators and workers are also shown archive, merge, restore and confirm; a plan designer only write, as its hook admits only write. The integration worker of a parts run gets "## Project knowledge of this run": the notes whose first revision a session of the run wrote (`noteRecord.createdBy`, any part attempt, merge or resolve worker; a note the run only updated is not listed), to fold into the area's notes before it opens the pull request.
- **A gardener tidies on a threshold.** On the plan loop, every 30 minutes, LADO asks each LADO mode project with its own knowledge folder whether it needs tidying: the note count reaches `noteRatio`% of 500, the "확인 필요" count reaches `staleCount` (only where LADO can compare), or the index is cut. Then it builds a work list (stale notes with their changed or missing sources, notes with sources missing on the base ref, notes sharing at least half their sources, and three or more notes whose slugs share their first two words; 24 KiB). **An empty work list starts no session**: the run ends as `nothing_to_do` and only moves the last run's time. Otherwise one gardener runs in the whole daemon at a time, on the plan stage's agent, model and effort (#103), in chat with permission mode auto, named "지식 정리 <project>". Its first message gives the work list and the run's change cap; its instructions replace the worker role: read the code, then confirm what holds, fix what is wrong with `write --base`, merge overlaps, archive what is out of date, change nothing it is unsure of, report only `keep` when nothing needs changing, and end with `ao lado knowledge garden-report` (YAML: summary ≤ 300 characters, up to 200 changes of `note`, `action` confirm|update|merge|archive|restore|keep, `into`, `reason` ≤ 300; 64 KiB).
- **The gardener is read-only three ways.** Its client request id is `lado:garden/<project>/<run>/<attempt>` with `LadoGardenerHash`; the session manager marks it `AO_LADO_PLAN_WORKER=1` (the read-only Claude tool lists and the plan worker hook) and `AO_LADO_KNOWLEDGE_GARDENER=1` (the gardener's hook decision: Read, Grep, Glob, LS, TodoWrite, git's read commands with filters, and the knowledge commands in the domain grammar; `ao lado plan submit` and everything else refused). The gate treats it as a plan worker: Codex gets a read-only sandbox, the permission ceiling is auto, and its spawn is granted only while its project's active run starts that attempt (`GardenSpawnGranted`; otherwise `LADO_GARDENER_REQUIRED`). The server takes only knowledge commands from it. Its writes record sources from the base ref, so a fixed note is fresh at once even when its worktree differs.
- **The server counts the changes.** `.lado/garden.json` holds the settings, the active run (attempts, waiting reason, session, the changes LADO counted) and the last 20 finished runs; reports go to `.lado/garden/<run>.json`, the last 20 kept. Each write, archive, merge (1 + `--from` count), restore and confirm of a gardener is counted under the project lock; past `maxChanges` it is `LADO_KNOWLEDGE_GARDEN_LIMIT`, and after its run ended `LADO_KNOWLEDGE_GARDEN_CLOSED`. The app shows the counts LADO made and each note's reason from the report. A run fails as `spawn_failed` (two attempts), `agent_unsupported`, `timed_out` (60 minutes), `ended_without_report`, `no_report` (its turn ended twice around one reminder), `empty_worklist` or `lado_mode_off` (the project left LADO mode before the session started); what it changed stays. It waits, with no task alert, as `gardener_busy`, `memory_tight`, `account_limited` or `agent_unavailable`. A run is only requested, manually too, for a project in LADO mode (`LADO_KNOWLEDGE_NOT_LADO_PROJECT`): its gardener could write nothing, and a run waiting for the mode would hold every other project's runs. After a restart LADO goes on with the runs the folder records.
- **Index priority.** When the index passes 16 KiB, notes go in by rank, then newest `updated`, then slug: (1) convention and pitfall notes not marked for checking, (2) other notes not marked, (3) marked convention and pitfall notes, (4) the other marked notes; they are still drawn by kind and slug. The truncation line says the notes left out are mostly marked for checking or old.
- **No schema change.** Archive, gardener state and reports are files in the knowledge folder, under its lock, as ADR 0010 chose for notes; concurrent LADO tasks had already collided on migration numbers (#95).

## Defaults and why

| Setting | Default | Range | Why |
| --- | --- | --- | --- |
| enabled | on | | A project at the limit cannot write notes and a cut index silently hides notes from every session; the empty-work-list rule keeps a healthy project from paying for a session. |
| noteRatio | 80% (400 notes) | 50–100 | Room to tidy before writes fail. |
| staleCount | 30 | 1–500 | Enough marked notes to be worth a session. From #188 the floor of the threshold below. |
| staleRatio (#188) | 20% | 5–100 | The stale threshold is max(staleCount, ⌈notes × staleRatio / 100⌉): 30 at 87 notes, 60 at 300. |
| indexOverflow | on | | The index is cut from about 90 notes on, which the work list filters. |
| maxChanges | 50 | 10–200 | Bounds what one run can get wrong; archive is undoable. |
| minIntervalHours | 24 | 1–168 | At most one run a day per project. A manual run ignores it and `enabled`. |
| cooldownHours (#188) | 168 (7 days) | 24–720 | How long a trigger a run left unresolved is held. A day keeps the daily loop; a week leaves the owner time to act on the notice. |

## Workspace projects

Freshness is not compared in a workspace project (every note is unchecked), so there confirm is `LADO_KNOWLEDGE_UNCHECKABLE`, `staleCount` is not a trigger, and the work list keeps only the overlap and slug-prefix groups. Comparing each source against its own repository's base ref is a follow-up.

## Alternatives

- **Delete notes.** Loses facts with no way back; archive with a reason and restore costs a file.
- **Raise the 500 limit for now.** It lengthens the cut index and only delays the problem; the owner can move note files out of the folder meanwhile (LADO takes that as an outside delete).
- **A gardener stage of its own in #103's table.** The stage column is a CHECK constraint, so it needs a table rebuild migration; the plan stage fits a read-only reading job and is a follow-up. Done in #188 (LADO migration 0040), below.
- **Database tables for the archive and runs.** Splits one folder's state across two stores and two locks, and needs a migration number.
- **Let the plan designer archive and merge.** Its session stops at the final submit and judges one plan; tidying is the orchestrator's, the workers' and the gardener's.

## Consequences

- A project at the limit can write again once it archives or merges, and the gardener keeps it below the limit on its own.
- The gardener's hook admits more command forms than the plan worker's, so `change_kinds` carried `auth`; the forms are exact regular expressions, tested both ways against the instructions.
- Archived copies are deleted after 180 days or past 1000 (`data_deletion`, audited).
- A gardener session costs tokens; the thresholds, the empty-work-list rule, the daily interval, one at a time and 60 minutes bound it, and the knowledge card turns it off.

## Holds, the index and the gardener stage (#188)

### Context

The gardener ran every day and changed many notes, yet the same trigger was there the next morning. `GardenDue` only looked at `minIntervalHours` and the conditions, never at whether the last run had cleared its condition. The index trigger was the worst case: the index was cut mostly by long Korean titles (up to 200 characters, three bytes each), the work list had no section for it, so a run ended as `nothing_to_do` and the trigger came back after 24 hours. Notes whose sources change often were marked again the day after a confirm, so `staleCount` (an absolute 30) kept firing as the project grew. And the gardener ran on the plan stage's model, which a project usually sets strong for plans.

### Decision

- **A run is judged by whether its condition cleared.** A run records `before` and `after` measures (`GardenMeasure{notes, stale, compared, indexDropped}`) and the trigger's metric decides: notes for `note_count`, notes needing checking outside the grace for `stale_count`, notes left out of the index for `index_overflow`. Changed notes do not count: a run that changed 50 notes and left the condition is unresolved.
- **Settled where the run ends.** `FinishGardenRun` and `FailGardenRun` measure `after` outside the lock and write `after`, `outcome` (`resolved`, `unresolved`) and `outcomeReason` in the same `garden.json` save that ends the run, so a result is never late because another project's gardener runs or LADO mode is off. A run that empties its work list at request (`nothing_to_do`) settles in the request's save. `GardenDue` writes only two things: a run whose settling failed (its survey failed or the folder was foreign at the end), and holds whose condition went away or whose time passed; it never writes on a foreign folder and re-reads the file under the lock before it writes.
- **Holds by reason.** Every unresolved run holds its own trigger (`garden.json` `holds`, one per trigger: `trigger`, `runId`, `since`, `until` = end + `cooldownHours`, `measure`, `reason`). A manual run records its measures but never holds.

  | Reason | When | Hold |
  | --- | --- | --- |
  | (resolved) | after the run the metric is below the threshold (`index_overflow`: no note left out) | none; an old hold of the trigger goes |
  | `nothing_to_do` | the work list was empty at request, or `empty_worklist` at start | held |
  | `no_session` | the run failed without a session (`spawn_failed` and the like): nothing changed to measure | held |
  | `not_reduced` | a session ran and the metric did not go down | held |
  | `still_over` | a session ran and the metric went down but is still at or over the threshold | held |

  `still_over` holds too: the issue asks for another run only when the condition got worse or the hold ended, and a smaller overflow calling the same run the next day is the loop this fixes. A hold ends when `until` passes, when the condition goes away, or when the metric gets worse: `note_count` by 25 notes (5% of 500) or at the 500 limit, `stale_count` by max(10, held/4), `index_overflow` by max(5, held/4) more notes left out. Small growth does not end it, since notes grow every day. Until then `GardenDue` skips the held trigger and looks at the next one. Audit `knowledge.garden_held` and `knowledge.garden_released`.
- **The owner is told once per hold.** The task loop reads `GardenHolds` (the file only, no survey) for each LADO mode project once a minute, whatever `GardenDue` says and whether another run is active, and puts a project orchestrator notice for each hold it has not seen (`garden_held:<project>:<trigger>:<runId>`; the notice key stops a repeat after a restart). Task alerts (`lado_alerts`) need a task id, which a gardener has not. The knowledge card shows the holds (condition, until when, reason), and "Tidy now" stays available.
- **The index shortens before it drops.** When the notes do not fit in 16 KiB, every title is cut at one cap (the largest of 24–199 characters that fits, with `…`); if that does not fit, every line goes in without its title (`- [[slug]] (rev N)`); only if that does not fit either are notes left out, in the #113 rank. One cap for all keeps short titles whole, is deterministic and is easy to test. The last line says which happened, and the whole index stays in `index.md`. When every full line fits, the output is unchanged to the byte, so no session's instructions change. `Truncated`, the API's `truncated` and `index_overflow` mean only "notes were left out"; the shortening (`Shortened`, `TitleRunes`) is only in the last line, not in the API or the app, so the card and the gardener see the same thing. When notes are still left out, the work list gets a "notes left out of the index" section (up to 40 slugs and how many notes to merge or archive), as shortening titles cannot help.
- **The stale threshold scales and a recent check counts.** The threshold is max(`staleCount`, ⌈notes × `staleRatio` / 100⌉). A note written or confirmed in the last 7 days (`LadoGardenRecheckGrace`, a constant) is neither counted nor in the work list, so a note whose sources change often is checked at most once a week. The "확인 필요" marks in sessions' indexes and the card's stale count are unchanged.
- **A gardener stage.** `garden` joins the stage models after `completion` (LADO migration 0040 rebuilds `lado_stage_agents` from 0035's definition with `garden` added to the CHECK). It runs the plan workers' harness and, unset, inherits the plan stage's final value (source `plan_stage`). It is read at every gardener spawn and not in the approval snapshot, so a change applies from the next run and sends no task to Review required. Settings → Runs and a project's LADO page show it as a group of its own.
- **Compatible.** The two new settings are optional in `PUT …/knowledge/garden` and keep the saved values when left out; every new `garden.json` field is `omitempty`, and an old file reads with the defaults.

### Alternatives

- **Judge by the number of changes.** A run can change many notes and leave the condition; that is the loop the issue saw.
- **Hold only `nothing_to_do` and `not_reduced`.** A run that shrinks an overflow by one note would run again every day.
- **A one-day cooldown, or the cooldown fixed.** A day is today's loop; a setting lets a busy project wait longer, and the range stops a hold from hiding a problem for more than a month.
- **Notice through task alerts.** They need a task id and show on the board's task card; a gardener has neither.
- **Drop notes first, or shorten the longest titles first.** Dropping hides notes that a title cut would keep; a per-note cut ranks notes against each other and moves with every new note.
- **Report title shortening as `truncated`.** The card would warn and the gardener would run for an index that loses no note.
- **A grace setting.** A third number nobody picks; it shares the cooldown's week.
- **The critic's value for the gardener.** The critic is usually the strongest model; the issue asks to run the gardener on its own, usually cheaper, model.

### Limits

- `after` is measured just before the save that ends the run; a write between them can shift it a little, and the next settling or the worse check corrects it.
- A hold can hide a real problem for up to `cooldownHours`; the notice, the card, the worse check and "Tidy now" are how the owner sees and overrides it.
- The 7-day grace and the 168-hour cooldown are fixed defaults; they can be revisited from the holds the card records after the first weeks.
- Workspace projects still do not compare freshness, so `stale_count` is not a trigger there and the grace does not apply.
