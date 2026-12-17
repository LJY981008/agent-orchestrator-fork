# LADO 24. Part reviews: a read-only reviewer reads each part before it merges, and AO's review of the integration PR reads only the boundaries

Date: 2026-12-17
Status: Accepted. Decided in issue #106, plan revision 2. Design in TDD §5.4 (part reviews), §5.9 (the two stages) and §8.5 (the boundary review and the approval condition); the route in TDD §13; the snapshot in HARNESS §8 (`lado-policy/5`).

## Context

In a run split into parts (§5.4, [ADR 0008](0008-parallel-parts.md)) the only review was AO's review of the integration pull request, after every part had merged and the integration worker had finished. A whole task's change was read at once, late, and a finding in one part went to the integration worker, who had not written that part. AO's review engine (`internal/review`, `service/review`) is bound to a pull request: a run is named by its PR URL and target SHA, and the reviewer posts inline comments on the PR. A part branch has no pull request.

## Decision

**Each part is reviewed by a read-only LADO session as soon as it reports done, before it merges; AO's review of the integration PR becomes the boundary review.** It applies when the run has parts and the plan says `review.required: true`; other runs are unchanged.

- **The part reviewer is a LADO session, not an AO review.** Putting a PR-less branch through AO's review would change much upstream code. The plan critic already shows the way: a read-only session that hands in its verdict with one here-document command. The reviewer gets the client request id `lado:part-review/<review id>`, its own hash, the marks `AO_LADO_PLAN_WORKER=1` and `AO_LADO_PART_REVIEWER=1`, a hook that allows reads, read-only git and gh and `ao lado part-review submit --request <id> --verdict <approved|changes_requested>` with the `LADO_REVIEW_EOF` here-document, the gate's grant only while its review row is starting it, and no knowledge writes. It reads the part's commits from the same repository objects (`git diff <base>..<head>`).
- **Review before merge.** A dependent part then starts on reviewed code, and no merged part has to be reopened. Only the head the reviewer approved merges: LADO stops the part's worker, reads the branch again and merges it when it is still that head; what the worker added since is reviewed in the next round. The cost is that a dependent part starts later by the review's time, which LADO records.
- **The live part worker fixes the findings.** The worker that reported done keeps running while it is reviewed (the watch does not nudge it). Findings go to it from the daemon; the part runs again and only a done report after the request counts. Its next done opens the next round over what it committed since. When the worker has ended, or the rounds ran out (3), the part merges as it is and the findings go to the integration worker (`handed_off`). A reviewer that fails both attempts leaves the part `failed`, and it merges; the boundary reviewer then reads that range in full.
- **Reviewers take no worker slot.** A part worker under review still holds its slot, so a reviewer that needed one could deadlock a small `MaxWorkers`. There is at most one per part, it is short, and LADO stops it once its verdict is read. The account hold, memory and disk waits still apply.
- **The boundary review reuses AO's review of the integration PR.** It keeps rounds, stall cancel, the round cap, inconclusive, findings to the integration worker and the thread check (#85). Its system prompt gets a section built from LADO's store: the ranges each part reviewer approved (not read again), the ranges no reviewer approved with the findings the integration worker took over, and what to check where the parts join.
- **Approval condition.** The review item waits while a part's review is unsettled. It passes when every part review approved and the boundary review approved. If a part merged as `handed_off` or `failed` and the boundary review approved, the item is `confirm` with the code `part_review_unapproved`: the developer sees the parts and their states in the integration approval and confirms them.
- **Two stages for the stage models (#103).** `part_review` runs the execution's harness and inherits the execution value. `boundary_review` runs the project's reviewer harness (`ProjectConfig.ResolveReviewerHarness(Worker.Harness)`) and inherits nothing: without a setting AO's reviewer picks its own model, as before. A value is passed to the review only when the reviewer that actually runs it (the plan's reviewer, else the project's) is the value's harness; otherwise the review starts without it and the item's note says `boundary model skipped`. Both values are fixed in the snapshot (`lado-policy/5`).

## Alternatives

- **Review after merge.** A dependent part would already have started on unreviewed code, and a finding would need a state machine that reopens merged parts. Rejected.
- **Put part branches through AO's review engine.** It needs a PR, or a deep upstream change that would collide at every sync. Rejected.
- **Restore an ended part worker to fix its findings.** Restore is tied to worktree cleanup, the restore gate and the model restore checks (#138, #140). The integration worker fixes them instead.
- **Block the run when a part merged without approval.** Issue #106 asks for every part and the boundary review to approve. Blocking would stop a run for a reviewer that failed twice. LADO merges such parts and asks the developer to confirm them at the integration approval instead, so the approval is never automatic without every approval. Whether to block is left for after real use.

## Consequences and limits

- `lado-policy/5` changes the snapshot bytes: every approved task still waiting when the daemon updates goes to Review required (`rules_changed`) once, as at #103. A running execution keeps its snapshot; a `lado-policy/4` run's part reviewer runs the execution's model and its boundary review AO's default.
- The submit route trusts the calling session as the critic's does: it must be the review row's running reviewer.
- AO's boundary reviewer is not a LADO session, so its tokens are not measured; LADO records when it first read each round's verdict (`verdict_seen_at`). Part reviewers' wait, review time and tokens are shown per part.
- `lado_part_reviews` has no change trigger in this version: a review state change alone (a reviewer linked, an approval) reaches an open app at the part's next state change or when the view mounts again.
- A part worker under review keeps its slot and its run time. If that proves too long, a later change can stop it and hand the fixes to a new worker.
- Single runs and runs without required review are unchanged; narrowing their re-review to what changed is not part of this decision.
