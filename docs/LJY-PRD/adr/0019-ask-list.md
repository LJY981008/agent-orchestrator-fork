# LADO 19. The Ask list: LADO workers' questions in the inspector's Ask tab, answered in place

Date: 2026-12-14
Status: Accepted. Decided in issue #129, plan revision 2. Reuses upstream's inspector module tabs and its Workers list (#9710). Design in TDD §5.11; the routes in TDD §13.

## Context

A LADO worker asks the developer through `ao report --needs-input` or through its chat's pending approval and input requests. Until now those reached the orchestrator as LADO notices or reports, the orchestrator asked the developer again, and the developer's answer went back through `ao lado relay`.

- The questions mixed with every other notice in the orchestrator's chat, and were easy to miss.
- The orchestrator's restatement could blur what the worker asked.
- Nothing showed which questions were still open.

Upstream had meanwhile added the inspector's module tabs (`VIEW_DEFS`, `LAUNCHER_ORDER`, the `+` launcher) and, for cloud orchestrators, a Workers list grouped by who owns the next step (`OrchestratorChildrenSection.tsx`, `worker-groups.ts`: Needs you, Working, In review, Ready to merge, Idle, Done).

## Decision

- **What is gathered.** In a project with LADO mode on, the questions of the workers LADO started for a task: an execution worker, a parts run's part, merge and integration worker (`domain.IsLadoAskWorkerClientRequestID`). Their needs-input notes as written, and their chat's pending `approval` and `user_input` activities. Left out:
  - the knowledge gardener (`lado:garden/`): it has no task;
  - plan workers (`lado:plan/`): their questions become the plan's open questions;
  - resolve workers (`_resolve`): ladoqueue's `followResolve` ends their needs-input in a `needs_human` alarm, so an answer would not start the resolve again;
  - sessions the developer opened, other projects, remote hosts and cloud sessions; the orchestrator's own chat requests (its composer shows them);
  - the verification confirm and a plan's open questions: the board's plan review and integration approval lanes handle them with the presence proof, and a second approval path would be one too many.
- **Worked out, not stored.** No Ask row exists. At each read `service/ladoask` works the open questions out of `reports`, `conversation_activities`, `conversation_messages` and `lado_relays` within a window of seven days. Only what the Ask list did itself is stored, in the new LADO table `lado_ask_answers` (LADO migration 0028, no foreign key, no change trigger): an answer delivered (`answered`) or a question moved to resolved without sending anything (`resolved`), with the audit events `lado.ask.answered` and `lado.ask.resolved` in the same transaction.
- **Open and closed.**
  - A needs-input question is a group of a session's needs-input reports after its last progress report (`checkpoint`, `stuck`, `done`) with the same key: `ni:` and the first 16 hex digits of the sha256 of the note with its white space folded. A repeat is one row with its count; the same note from two sessions is two rows.
  - It closes when the Ask list answers or resolves it (reports up to the record's time), when a later progress report comes, or when a delivered relay or a developer chat message (`role` user, `origin` human or `authored_by_user`) reaches the worker after it. The last two show in Resolved as closed by `relay` or `chat_message`. Asked again after it closed, it opens again.
  - A chat request is one question per pending activity (`chat:<requestId>`); it goes when the activity is no longer pending.
  - A question of a worker that ended or whose agent exited is Gone: it takes no answer, only a move to resolved, and counts as open until then.
- **The answer's path and trust.** A needs-input answer goes through the session manager's `SendWithOptions` with `AuthoredByUser` and no sender session, the LADO gate's human path the app's composer takes; it quotes the first 300 characters of the question. A chat approval goes to `chat.Service.Resolve`, a chat input request to `ResolveInput`, the calls upstream's `pending_respond` makes. Nothing is recorded unless the delivery succeeded, so a failed answer leaves the question open to send again. A record means "handled through the Ask API", not proof that a person was present: the composer's routes (`/conversation/messages`, `/send` with `userAuthored`) are open on the loopback without the presence proof too, and putting it on the Ask answer alone would close nothing. Plan and integration approvals keep the presence proof.
- **The orchestrator.** The report coordinator's `claim()` gets one hook (`CoordinatorDeps.Brief`): for a needs-input report of an Ask worker in a LADO mode project, the in-memory note becomes the one-line notice `LADO 알림: #N 워커 질문 — 앱 Ask 탭에서 답한다` (`domain.LadoNoticeAskIn`, in English for other response languages). The stored report, the batch token, the acknowledgement and the retries are unchanged, and the Ask tab reads the note from the database. A store error keeps the note, so no question is lost. Brief and the list use the same test, so every report that becomes a notice is a row of the tab. The orchestrator's standing instructions point at the Ask tab, tell it not to restate or answer the question, allow the relay when the developer gives it the answer, and forbid `pending_respond` on a worker's request and the Ask answer and resolve APIs.
- **The app.** A local session of a LADO mode project gets the Ask tab (`ask`) in both rails and in the `+` launcher, with the project's open count; the sidebar shows the count beside the project's name. The tab's body is upstream's Workers list fed through one new prop, `source` (the LADO workers instead of the cloud query, no message, Kill or cloud telemetry, a `rowDetail` under each row): a worker with an open question gets status `needs_input`, so upstream's `classifyWorker` puts it under Needs you unchanged, with its questions, their issue, time, repeat count and text (`ChatMarkdown`, no raw HTML) and the answer under its row. Chat requests render with upstream's `ApprovalCard` and `ElicitationDock`. Gone questions show above the list in an always-open "Worker ended" section, because upstream folds ended workers under Done; closed questions show in a folded Resolved section.

## Alternatives

- **A new panel shell and stored Ask rows** (plan revision 1): `lado_asks`, its sources, a sync loop every 10 seconds and change triggers. The source tables already hold the text and the state; a copy needs sync, deduplication and change events again.
- **A presence-signed answer API** through the desktop main process (revision 1's desktop part). Five more files, and the same gap stays open on the composer's routes. Closing the loopback's human-name paths (`/send userAuthored`, the Ask answer and resolve, `pending_respond` on a LADO worker's request) moves to #138.
- **Holding the report back from the orchestrator.** It needed the acknowledgement path changed for batches without reports; Brief changes only the text.
- **A dismiss without a record.** Resolve leaves a record and an audit event, so Resolved shows what closed and how, and the worker never gets a second answer to a question already answered at its terminal.

## Consequences

- Upstream files carry seams only, each marked `LADO fork:` and listed in TDD §1.2: `service/report/coordinator.go` (Brief), `daemon/daemon.go` and `httpd/api.go` (wiring), `OrchestratorChildrenSection.tsx` (`source`, `rowDetail`), `SessionInspectorView.tsx`, `SessionInspector.tsx` and `ui-store.ts` (the `ask` tab), `Sidebar.tsx` (the badge) and `hooks/useConversation.ts` (`toActivity` exported).
- The list costs a few indexed reads per request (`idx_reports_session`, `idx_conversation_activities_pending`, the conversation's message order) over seven days, only for LADO mode projects; the tab reads it every 5 seconds while it is on screen, the counts every 10 seconds.
- Open questions: whether chat requests should also send the orchestrator a notice; how a terminal worker that is mid-turn takes a pasted answer; whether verification confirms, plan open questions, review threads, and the local orchestrator's Summary Workers section should use this source later.
