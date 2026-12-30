# ao lado

LADO commands for a project in LADO mode. This page covers the four a session
uses with the developer: `ao lado limits`, `ao lado relay`,
`ao lado bundle propose` and `ao lado permit request`.
Run `ao lado --help` for the others (`plan`, `knowledge`, `timings`).

## Syntax

```text
ao lado limits [--json]
ao lado limits release <account-key> --reason <text> [--json]
ao lado relay --task <task id or issue number> --message '<instruction>' --evidence-file - [--session <id>] [--outside-plan] [--json]
ao lado bundle propose --stage '<task,task>' [--stage '<task,...>'] [--after '<task,...>'] [--note <text> | --note-file -] [--json]
ao lado permit request [--json] < items.json
```

---

### ao lado limits

List the account usage limits LADO recorded, held or released.

While an account is at its usage limit, LADO holds every new worker on that
account until the reset time: plan workers and queued runs wait as
`account_limited`. When the usage limit account move setting is on, a new
worker starts at once on another registered account of the same agent that
has room for its model, with the same agent and model, and waits only when no
account has room. LADO releases a limit by itself at its reset, when a worker
stopped at the limit completes its next turn, and when it sees the account
logged in to another login (it records only a hash of the login, never the
email). The table shows each account key (such as `claude:device-claude`, the
computer's own Claude login), whether the limit is `active`, `released` or
`expired`, its reset time, and why and when it was released.

### ao lado limits release

Release an active limit by hand, such as after the developer logged in to
another account and LADO did not notice.

```text
ao lado limits release claude:device-claude --reason "the developer logged in to another account"
```

- `<account-key>` is a key from `ao lado limits`.
- `--reason` is required, 1 to 500 characters; LADO keeps it in its audit log.
  Without it, or without the key, the command exits 2.
- LADO checks the `account_limited` waits again, so they start on the
  dispatcher's next pass, and resumes the workers the limit stopped within a
  minute.
- An unknown key is `LADO_ACCOUNT_LIMIT_NOT_FOUND`; a limit already released or
  past its reset is `LADO_ACCOUNT_LIMIT_NOT_ACTIVE`.

Never edit LADO's database to release a limit.

---

### ao lado relay

Have LADO relay the developer's instruction to a running worker of a task, as
a LADO project's orchestrator. `ao send` to a LADO worker is refused; this is
the only way to instruct one.

```text
ao lado relay --task 49 --message '<the instruction>' --evidence-file - <<'LADO_EVIDENCE'
<the developer sentence, exactly as typed>
LADO_EVIDENCE
```

- The evidence is the developer's sentence to you, word for word, from the
  last 24 hours. Keep the heredoc delimiter quoted so the shell changes
  nothing in it.
- `--task` is the task id or the issue number (`49`, or `'#49'` quoted).
- `--session` picks the worker when several of the task's workers run.
- `--outside-plan` marks an instruction that adds a step or a path the
  approved plan does not have.
- `AO_SESSION_ID` names you. When LADO refuses, tell the developer its reason
  as it gave it.

---

### ao lado bundle propose

Propose the order in which the developer approves several plans, as a LADO
project's Chat orchestrator, when the developer asks which plans to approve
or in what order. Proposing approves nothing.

```text
ao lado bundle propose --stage '#141,#142' --stage '#150' --after '#139' --note '<why this order>'
```

- Each `--stage` lists one stage's tasks, comma separated, stage 1 first. A
  task of a later stage starts only after every task of the earlier stages
  merged. Quote each `#`.
- `--after` names tasks outside the bundle, such as running ones, that every
  task waits for.
- Each task's latest plan must be one the developer may approve now.
- An approval card shows in your chat. The developer approves there with the
  AO desktop app's confirmation, and may leave tasks out, change stages or
  release waits. A new proposal replaces your open one.
- Never say a plan or the bundle is approved unless the card shows it
  approved. `AO_SESSION_ID` names you; a terminal orchestrator has no card,
  so LADO refuses its proposal.

---

### ao lado permit request

Ask the developer ahead for messages or refunds the send gate would stop.

In a LADO session of Claude Code (orchestrator, worker or automation) a hook
checks every tool call before it runs. The last step of sending a mail or
message or of a refund (a send or refund button, Enter in a message field, a
send or refund MCP tool, a mail or refund command) runs only with the
developer's permission. Without one the call is refused with a reason that
starts with `LADO 전송 확인:`, and a card shows what goes to whom above the
chat input and in the Ask tab. When the developer allows it there, a message
tells you: do the same step again, unchanged, and it passes once.

When you will send several items, ask for them in one request instead:

```text
ao lado permit request <<'EOF'
{"items":[{"kind":"message","via":"browser","place":"mail.example.com","to":"buyer@example.com","content":"Body: Your order shipped today.","summary":"Reply to the buyer"}]}
EOF
```

- `kind` is `message` or `refund`; `via` is `browser`, `tool` or `command`;
  `place` is the site host, tool name or program. `to` is the recipient, or
  for a refund the order or person; `content` is everything that goes out,
  one `name: value` line per field you type. `page` and `summary` are only
  shown.
- An item matches a step later only when the kind and place are the same, the
  recipient is in the recipient field or the page's title or address, the
  content is the same after spacing, and nothing else was typed.
- Each item passes once. Changing a recipient or a character of the content,
  or doing it a second time, asks again. A permit is kept in the daemon's
  memory only: after a daemon restart an unused one is gone.
- A permit used by a step that did not run (the tool failed or another check
  stopped it) is not given back.
- A declined item is refused again without a new card. Do not try it another
  way: no other tool, coordinate click or script.
- `AO_SESSION_ID` must name the session that sends.
