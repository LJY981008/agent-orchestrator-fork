# LADO 16. Generated files are made once at integration, and LADO reserves migration numbers

Date: 2026-12-09
Status: Accepted. Decided in issue #128, plan revision 2, approved 2026-12-09. Extends parallel parts ([adr/0008](0008-parallel-parts.md)) and the separate LADO migration track ([adr/0004](0004-data-same-db-separate-migration-track.md)). Design in TDD §1.3, §4.2, §5.3, §5.4 and §7.3.

## Context

Of 216 LADO verification rejections between 2026-10-28 and 2026-12-08, 75 (35%) were overlaps with other work (`base_overlap` and the like), with the overlap wait off so tasks run in parallel. The overlaps were rarely in the work itself. They were in files every task touches:

- **Generated files**: sqlc `gen/`, `openapi.yaml`, `schema.ts`, `tray-catalog.generated.ts`. They were already in `LadoDefaultOverlapIgnore`, but parts that committed them conflicted in `merge-tree` and started a merge worker, resolve workers merged them by hand, and a project that set its own ignore list lost the defaults.
- **Migration numbers**: two open tasks took the same LADO migration number and the main daemon could not open its database (#95). Goose on `migrations_lado/` allows no number out of order, so a lower number merged late breaks a database that applied a higher one. Two tasks also chose the same index name (#111).
- `base_overlap` counted any other PR's migration as an overlap when a plan named the migration folder.

## Decision

- **Generated files are a project setting with a default.** `LadoProjectSettings.GeneratedFiles()` returns `{paths, command}` entries; projects cannot edit it yet, so it is always this repository's list (sqlc `gen/**`, `openapi.yaml` with `schema.ts`, `tray-catalog.generated.ts`). `routeTree.gen.ts` is left out: only the renderer's vite build writes it, and nothing checks it in CI. Prompts carry only the entries a plan's paths may name, so other projects see nothing.
- **They never overlap.** `OverlapGlobs()` = the ignore list (the project's or the default) ∪ the generated globs, for task overlap, part overlap and `base_overlap`. CI `codegen-drift` and `tray-catalog.test.ts` still prove that regenerating changes nothing.
- **Parts do not commit them; integration makes them once.** Every worker prompt ends with one shared paragraph whose rule depends on the role. Part workers restore and clean the generated folders before each commit. The integration worker, or a single worker in its last step, merges the latest base and regenerates in a commit of its own. Merge and resolve workers take one side and regenerate. AGENTS.md says the same in one line, so its "commit generated files with the change" rule still holds for the final PR.
- **A safety net in part merges.** When every file `merge-tree` reports as conflicting is a generated file, LADO commits the merge with the integration side's version of those files. It writes that tree through a temporary index, with no checkout. Any other conflicting file still starts a merge worker.
- **Numbers are reserved at dispatch, not at approval.** The approval commits the queue entry, and the queue runs every 15 s, so a reservation made after approval could come after the dispatch. The dispatcher knows the commit the worker starts from. For each sequential track the plan adds to, it reserves max(the larger of the remote-tracking and the local base's largest number, the project's other open reservations) + 1. The reservation is idempotent (`EnsureLadoMigrations`). A failed reservation starts no worker and is retried on the next pass. A repository whose base cannot be read gets no reservation and starts as before.
- **Timestamp tracks are left alone.** A track whose largest number has 14 digits or more is numbered by time. AO's core track uses `npm run migration:create`, the `shippedMigrations` ledger and `burnedVersion`, and CI's `TestMigrationVersionLedger` checks them. LADO only tells workers to follow those rules. The ledger file joins `LadoDefaultOverlapIgnore`, since it is append-only and CI catches a bad merge of it.
- **A clash is a `base_overlap`.** Suppose the base took, since the head's merge base, a number at or above the head's new one on a sequential track, in a file whose content differs between tip and head. Then the head's migration files join the overlap and `migrationClashes` explains why. Approval revocation, resolve workers, task state and the merge gate already follow `base_overlap`. A new code would have let an approved PR keep its approval while the same number merged under it. Files the base added and the head did not change no longer overlap. The PR's own squash merge and another PR's identical file never clash (#75).
- **Verification renumbers before it records.** For each clash, LADO calls `RenumberLadoMigration` on that one track, with the floor at the tip's largest number, whether the worker lives or not. A live worker's fix request and a later resolve worker's prompt (through `RunInput`) then name the same new number.
- **Reservations end on cancel, on a plan that drops the track, or on a renumber. A merge does not end them.** The merged number is on the base, and keeping the reservation stops LADO from handing it out again before `origin/main` is fetched. The issue's "release on merge" is read as "the base's number covers the reservation".
- **Name clashes go to the critic.** The critic's first message lists the project's open tasks, their PR URLs, reservations and pinned plans. A clash of table, index, column or trigger names is a P1. Sharing a sequential track is only a note.

## Alternatives considered

- **A separate `migration_clash` code**: rejected, because revocation, resolve and the merge gate would all need it, and missing one leaves an approved PR over a broken base.
- **Reserving at plan approval** (the issue's wording): rejected for the race with the queue above.
- **`git merge-tree -X ours` for generated conflicts**: rejected, because it depends on the git version and would also resolve files outside the list.
- **An editable generated file list in this change**: deferred. Saving it needs a new signed presence channel in the desktop app (shared, preload, bridge stubs, test setup, tray keys and 10 locales, about 12 files). The default list covers this repository, and another project gets no entry.

## Consequences

- Migration `0023_lado_migration_reservations.sql` adds one table, with no trigger and no foreign key.
- The task view does not show reserved numbers. They appear only in prompts and in the audit log (`migration.reserved`).
- A follow-up must add editing of the generated file list, with a refusal of wide globs, because the merge safety net trusts the list.
