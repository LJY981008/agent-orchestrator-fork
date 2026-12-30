# LADO 34. A mail or message send and a refund run only when the developer allowed that exact one in the desktop app; a hook judges each tool call before it runs

Date: 2026-12-30
Status: Accepted. Decided in issue #282, plan revision 1. Builds on the human-presence approval channel ([adr/0002](0002-human-presence-approval-channel.md)), the enforcement points ([adr/0003](0003-enforcement-points.md)) and the Slack draft approval ([adr/0031](0031-slack-connector.md)). Hook lines in TDD §1.2; the upgrade check in upstream-sync.md; the `ao lado permit request` guide in `backend/internal/skillassets/using-ao/commands/lado.md`.

## Context

An orchestrator asked the developer a question in its answer, then a LADO notice (a worker's report) started a new turn. The agent read the notice as leave to go on and sent a mail from the browser that the developer had not seen. Nothing in LADO stood between an agent's tool call and an irreversible send or refund: the prompt asked for care, and the agent decided.

The plan counted the shape of this PC's orchestrator browser clicks: about 88% of Chrome clicks carry only coordinates, about 12% an element number that an earlier `read_page` or `find` result names, and Enter was pressed 49 times. A click's `action_summary` is the agent's own words.

## Decision

1. **A PreToolUse hook judges the call in code.** In `ao hooks` (`cli/hooks.go`), after the LADO blocks, `answerLadoSendGate` (`cli/lado_send_gate.go`) runs only in Claude Code sessions with one of the five LADO launch marks `ladoGuardEnvs` installs the matcherless PreToolUse hook for (orchestrator, execution worker, worker automation, read-only automation, plan worker). `ladosend.Judge` reads the call and, for a browser click or Enter, the end of the session's transcript (the subagent's own file when there is one, at most 8 MiB from the end), and returns `pass`, `reread` or `final`:
   - A send or refund button whose name is certain, Enter in a message field, a send or refund MCP tool, and `mail`·`sendmail`·`stripe` refund·`aws ses` style commands or `curl` to known send and refund addresses are `final`.
   - A coordinate click, or a number whose name is not found, on a tab where something was typed, on a compose or refund screen, or whose `action_summary` speaks of sending is `reread`: the agent reads the page again and clicks by number. No card shows; the agent can clear it alone.
   - Everything else passes, with no daemon call: reading, moving, typing, saving a draft, links and menu items, buttons with another name, search-field Enter, `mcp__ao__*` session tools, the LADO Slack connector, loopback pages and `ao lado browser`.
   - A `browser_batch` or `batch --steps` is judged step by step; one step that does not pass stops the batch.
   - `permission-request` events are not judged: the same call went through pre-tool-use first, and a second judgement would use a permit twice.
2. **Only `final` asks the daemon** (`POST /api/v1/lado/send-checks`). The daemon keeps permits in memory (`service/ladosendpermit`). An item's fingerprint is the sha256 of kind, via, place, to, toKnown and content after spacing; page and summary are shown only. A permit is used once. The same `toolUseId` gets the same answer. Without a permit the daemon makes a waiting card, or returns the one with the same fingerprint; a declined item is refused in the same session without a new card.
3. **Permission exists only through the desktop app's native confirmation.** `POST /send-permits/{id}/approve` needs `X-LADO-Presence` for action `send.permit` on subject `"<permitId>:<sha256>"`. Desktop main reads the permit again with `GET /send-permits/{id}` and builds the dialog from that answer only; a different sha256, or a status other than pending or declined, is refused without a dialog. A LADO notice, a worker report, another session's text, or an issue or mail body cannot make this proof, so none of them is permission. Who started the turn is not used: a permitted send goes on in a turn a notice started.
4. **The card shows what goes to whom.** `LadoSendPermitDock` sits above the chat input of a local LADO session and in the Ask tab, which shows every session of the project, so a terminal session, worker or automation can be released too. After approval or decline the daemon tells the session through `ladoWakeMessenger`: do the same step again unchanged, or do not do it again.
5. **Several sends can be asked ahead in one card.** `ao lado permit request` posts `{"items":[...]}` to `POST /send-permits`. A declared item matches only when kind and place are the same, the declared recipient is in the observed recipient field or the page title or address, the content is the same after spacing, and no unexplained input was typed; each item passes once.
6. **Hook time.** The pre-tool-use deadline is 5 s (`claudeToolHookDeadline`), stdin included. Reading the transcript and waiting up to 1 s for the latest result take 1.5 s together; the daemon call takes the shorter of 3 s and the time left minus 0.3 s; the last 0.3 s is kept for writing the refusal. A `final` with less than 0.3 s left is refused without a daemon call.
7. **Failures.** For a `final`, a daemon that errs, does not answer, or a deadline too short refuses. A transcript that cannot be read in 1.5 s refuses browser clicks and Enter only, with the reason. An unparsable payload, a stdin timeout or a hook process that dies passes, as Claude Code does by default: blocking without knowing the tool would stop all work.
8. **One output.** `holdLadoHookOutput` holds the earlier LADO blocks' output. When one already refused the call the gate is not asked, so one JSON goes out and no permit is spent. Every refusal reason starts with `LADO 전송 확인:`; the transcript reader uses it to keep a tab's typed values after a blocked click and clears them only after a `final` that passed.
9. **Defaults the developer may change.** Writing "send it" in chat is not permission; a permit used by a step that then did not run (the tool failed, or another hook or permission dialog stopped it) is not given back, because a chat session has no post-tool hook that proves the failure and asking once more is safer than refunding twice; permits live in daemon memory only, so a daemon restart forgets unused ones and no mail body reaches the database; the gate covers LADO workers and automations as well as the orchestrator; loopback pages are not stopped.
10. **The audit keeps no recipient or body.** `lado.send.permit_requested`, `_approved`, `_declined` and `_used` record the permit id, session id, source, sha256, kinds and character counts only. No new 500 error code is made.

## 못 막는 길

- 스크립트 파일이나 별칭 안의 전송, 목록에 없는 자체 전송 주소와 이름이 다른 도구
- `javascript_tool` 로 누르는 버튼, 바탕화면 조작(computer-use)
- 입력도 작성 화면 표시도 없는 화면의 좌표 클릭. 화면을 읽지 않은 채 미리 채워진 내용을 보내는 경우가 여기에 든다
- 누르면 바로 보내는 링크·메뉴 항목
- 이름을 읽었지만 이름과 다른 일을 하는 버튼
- Codex 등 다른 하네스, LADO 를 켜지 않은 프로젝트, 루프백 화면
- stdin 을 읽다 기한이 끝나거나 훅 프로세스 자체가 죽은 경우

반대로 "환불" 버튼이 양식만 여는 화면에서는 한 번 더 묻게 된다.

## Consequences

- An agent that meets a refusal waits for the card or asks ahead; it is told not to try another tool, a coordinate click or a script. The reasons of the gaps above are the reason that rule stays in the refusal text.
- A browser tool whose output shape changes makes names unknown: a click on a tab with typed values or a sending `action_summary` becomes `reread`, but a click known only from the screen may slip. The replay cases in `backend/internal/cli/testdata/lado_send/` (made-up names, `example.com` only) run the whole hook path in `TestLadoSendGateReplay`.
- Hook lines can be lost silently in an upstream merge: the hold and the gate block in `cli/hooks.go`, `newLadoPermitCommand` in `cli/lado.go`, `LadoSendPermits` in `daemon/daemon.go` and `httpd/api.go`, and `ladoSendPermitOperations()` in `specgen/lado_operations.go`. upstream-sync.md lists them.

## Alternatives

- **Block every coordinate click.** 88% of clicks would stop.
- **Allow sends only through set integrations.** Every mail, shop and payment service would need its own connector.
- **Hold LADO notices while a question waits.** The question was a sentence in an answer, so the daemon cannot know it waits; worker reports would be late; and a wrong send in a turn the developer started would stay possible.
- **Match the developer's chat words to the action.** The chat cannot prove a person wrote the words, and "send that" has to be guessed to one item. The card binds the permit to what actually goes out, as the Slack draft approval does.
- **Give a permit back when the step failed.** A chat session has no post-tool hook to prove the failure; a double refund is worse than asking again.
