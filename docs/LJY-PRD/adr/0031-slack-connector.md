# LADO 31. Slack connector: new connectors reach the orchestrator only, a Slack connector reads only the channels a project allows, and a message leaves only after the developer approves its full text

Date: 2026-12-28
Status: Accepted. Decided in issue #253, plan revision 1. Builds on the connectors feature (upstream `service/connectors`, LADO tab #162) and the human-presence approval channel ([adr/0002](0002-human-presence-approval-channel.md)). Setup guide in [slack-connector.md](../slack-connector.md); design in TDD and the upgrade check in upstream-sync.md.

## Context

Slack runs an official remote MCP server at `https://mcp.slack.com/mcp`. Added as an Orchestrator connector it would give every session, workers included, the user's Slack token through the daemon's relay `/mcp/s/{sessionId}/connectors/{key}`: any channel, DMs, search, and sending as the user. An agent reading a channel can also meet text written to steer it. The issue asks for three limits the daemon enforces, not the agent's prompt:

1. which sessions receive a connector (new connectors: the orchestrator only),
2. which channels a Slack connector reads (per project),
3. what leaves (only a message the developer saw in full and approved, sent once).

Before designing the Slack side the worker checked what Slack publishes without a token. The worker did not create a Slack app or log in, so some facts stay unconfirmed.

### What Slack publishes (checked 2026-12-28)

| 항목 | 값 | 확인됨/미확인 | 출처 |
|---|---|---|---|
| MCP endpoint and transport | `https://mcp.slack.com/mcp`, Streamable HTTP only; SSE transport not supported | 확인됨 | docs.slack.dev/ai/slack-mcp-server |
| Unauthenticated call | `401`, `WWW-Authenticate: Bearer resource_metadata="https://mcp.slack.com/.well-known/oauth-protected-resource"`, body error `-32001 missing_authorization_header` | 확인됨 | `POST https://mcp.slack.com/mcp` without a token |
| Protected resource | resource `https://mcp.slack.com`, authorization server `https://mcp.slack.com`, bearer in header | 확인됨 | `GET https://mcp.slack.com/.well-known/oauth-protected-resource` |
| Authorization endpoint | `https://slack.com/oauth/v2_user/authorize` | 확인됨 | `GET https://mcp.slack.com/.well-known/oauth-authorization-server` |
| Token endpoint | `https://slack.com/api/oauth.v2.user.access` | 확인됨 | same metadata |
| Dynamic client registration | not offered (no `registration_endpoint`); the docs say DCR is not supported, so a client id from a Slack app is required | 확인됨 | same metadata; docs.slack.dev/ai/slack-mcp-server |
| Token endpoint auth methods | `["client_secret_post"]` | 확인됨 | same metadata |
| PKCE | `code_challenge_methods_supported: ["S256"]` | 확인됨 | same metadata |
| Scopes LADO requests | `channels:history`, `groups:history`, `chat:write` are in `scopes_supported` | 확인됨 (advertised) | protected-resource and authorization-server metadata |
| Scopes the read tools need | the docs' table lists `channels:history`, `groups:history`, `mpim:history`, `im:history` for reading a channel or thread; whether the tools work with only the first two is not known | 미확인 | docs.slack.dev/ai/slack-mcp-server (scope table) |
| Scope the send tool needs | `chat:write` | 확인됨 (docs) | docs.slack.dev/ai/slack-mcp-server (scope table) |
| App setup | the app turns on "Slack Model Context Protocol (MCP) Server" under Agents, adds user scopes and the redirect URL under OAuth & Permissions; only internal and Marketplace apps may use the MCP server | 확인됨 | docs.slack.dev/ai/slack-mcp-server/developing |
| MCP switch name in the app settings and manifest | the app settings' Agents screen has the switch "Slack Model Context Protocol (MCP) Server"; the app manifest shows it as `is_mcp_enabled: true` | 확인됨 | the developer, on the real Slack app settings screen, 2026-12-28; not found in the public docs |
| Confidential client | "use your app's client_id and client_secret" | 확인됨 | docs.slack.dev/ai/slack-mcp-server |
| Code exchange without a secret | allowed only for an app that turned PKCE on (public client); otherwise unknown | 미확인 | docs.slack.dev/authentication/using-pkce |
| `http://localhost` redirect | counts as a desktop redirect only when the app turned PKCE on; turning PKCE on cannot be undone except by Slack support | 확인됨 | docs.slack.dev/authentication/using-pkce |
| PKCE refresh tokens | expire after 30 days | 확인됨 | docs.slack.dev/authentication/using-pkce |
| `https://localhost` and `http://127.0.0.1` redirects | accepted or not | 미확인 | — |
| Token response shape | top-level `ok`, `access_token`, `token_type`, `scope`, `user_id`, `team{id,name}`; not under `authed_user` | 확인됨 (docs) | docs.slack.dev/reference/methods/oauth.v2.user.access |
| Token error shape | `{"ok":false,"error":"invalid_code"}`; errors include `invalid_refresh_token`, `invalid_token`, `expired_token`, `bad_client_secret`, `bad_redirect_uri`; "Callers should always check the value of ok" | 확인됨 (docs) | same page |
| Token error HTTP status | assumed `200` with `ok:false` | 미확인 | — |
| Refresh token / `expires_in` without rotation | present or not | 미확인 | — |
| Identity | `auth.test` needs no scope and answers `team`, `team_id`, `user`, `user_id`, `url`; failure `{"ok":false,"error":"invalid_auth"}` | 확인됨 (docs) | docs.slack.dev/reference/methods/auth.test |
| `auth.test` with the MCP-issued user token | works or not | 미확인 | — |
| Tool name style | `slack_` prefix (`slack_get_file_upload_url`, `slack_complete_file_upload` are named in the docs) | 확인됨 | docs.slack.dev/ai/slack-mcp-server |
| Read channel tool | `slack_read_channel` with `channel_id`, `limit`, `cursor`, `oldest`, `latest` | 미확인 | plan candidate; a third-party catalog (speakeasy.com MCP gateway catalog) lists similar names |
| Read thread tool | `slack_read_thread` with `channel_id`, `message_ts`, `limit`, `cursor`, `oldest`, `latest` | 미확인 | plan candidate; same catalog lists `slack_read_thread` |
| Send tool | `slack_send_message` with `channel_id`, `message`, `thread_ts` | 미확인 | plan candidate; same catalog lists `slack_send_message` |

The three tool rows are the reason the tool table is data in one file (`backend/internal/service/connectors/lado_slack_tools.go`): fake-server tests prove the policy, not the names. Reading and sending work against real Slack only once the table matches the real `tools/list`. A connector whose tools do not match shows the names and argument names the server sent under "막힌 도구", so the developer can copy them and the table can be fixed in one place.

## Decision

- **One `lado` field on the connector record.** `mcp-connectors.json` (0600) keeps its shape; a `lado` object (`omitempty`) holds the receiving sessions, the Slack app's client id and secret, the redirect mode and the redirect URL saved with them, the Slack identity, the per-project channels and the tools the server announced but the table blocked. No database table, so no migration. An old file without the field reads as before.
- **Receiving sessions: `orchestrator` or `all`, empty is `all`.** `ForSession` leaves a connector out of a session that may not receive it, and `admit` refuses the session's token for `ServeProxy` and `ServeLaunch`, so a session that kept an old server entry cannot call it either. The daemon answers the session's kind through a separate hook (`SetLadoSessionKind`); only `domain.KindOrchestrator` counts, and a store error, a missing session or a missing hook all block. The existing project lookup is not used for this, because it opens on error.
- **New connectors are `orchestrator`; the repository harness split keeps `all`.** HTTP create (screen and CLI), a chat proposal's approval and Import save `orchestrator`. Import counts as new: it reads Claude Code, Codex or Cursor settings and makes a new record while the original agent settings stay, and the issue sets the default of a new connector to the orchestrator only. The add and import dialogs say so ("오케스트레이터만 받습니다…"). The harness split (#119) saves `all`, because it moves a server workers already used from a repository's `.mcp.json`; the default would take tools away from them. A chat session a person opened has kind worker and so does not receive a new connector either, until the setting says `all`.
- **The access setting changes only through `/api/v1/lado/connectors/{id}/access` with a presence proof.** `POST` and `PATCH /api/v1/connectors` cannot set it. Narrowing needs the proof too: one path means no comparison mistake can widen access, and turning a connector off still needs none in an emergency. The read routes (`GET …/access`, the draft list) and declining a draft need no proof, as they reveal no secret and send nothing; they live under `/api/v1/lado`, a prefix the LAN listener already refuses.
- **Slack sign-in uses the app's client id.** With a client id the handler uses `PreregisteredClient` and a scope filter that requests only `channels:history`, `groups:history` and `chat:write`; without one it keeps dynamic registration. A scope the server does not advertise fails sign-in naming the missing and the advertised scopes. The client secret is optional, write-only (the response says only whether one is saved) and has no CLI option. A token-endpoint transport turns Slack's `ok:false` expiry and revoke errors into `invalid_grant`, so an expired login asks to sign in again instead of retrying.
- **The redirect URL is chosen per connector and checked against the daemon.** `http://localhost:<port>/oauth/mcp/callback` finishes by itself but needs PKCE on the Slack app (one way, 30-day refresh). `https://localhost:<port>/oauth/mcp/callback` cannot load, so the developer pastes the address into the existing field. The URL in effect is saved with the app info; when the daemon's port later differs the connector answers both and the screen warns.
- **Identity comes from `auth.test`.** After sign-in and each check LADO stores the workspace and user id and name. While identity is unknown reads still work but no draft is made: nobody approves a message without knowing whose name it leaves under.
- **The relay rebuilds what it sends to Slack.** A connector whose host is `slack.com` or a subdomain always gets the policy; there is no switch, and the preset name or key decides nothing. Batches and GET streams are refused, DELETE passes. Allowed methods are `tools/call` (rebuilt from `jsonrpc`, `id`, `method`, `params.name`, the checked arguments and `_meta` as is) and `initialize`, `notifications/initialized`, `notifications/cancelled`, `ping`, `tools/list` (top-level keys `jsonrpc`, `id`, `method`, `params` only, `params` re-serialized as a value). Duplicate keys at any depth, also differing only in case, are refused, and numbers keep their text. A channel must start with `C` or `G` and equal an allowed id of the session's project; an empty list allows nothing. `tools/list` answers (JSON and SSE) list only the table's tools whose input has the expected arguments, plus `lado_draft_status`. A read result gets a first content item saying the text is external and not the developer's instruction.
- **A send becomes a draft.** The send tool never reaches Slack from a session. The relay keeps a draft in memory (30 minutes, 5 pending per session, at most 4,000 characters, no control or direction-changing characters except newline and tab) and answers its id at once. Approval is bound to the sha256 of the connector id, tool, rebuilt arguments and identity; the approval rechecks the connector is on, the identity, the channel, the receiving sessions and the expiry, records the proof and an audit event without the body, and only then sends once from the daemon with a 60-second limit. A drop after sending is `unknown` and is never retried. `lado_draft_status` answers only the calling session's drafts.
- **The developer approves in the desktop app.** Main reads the draft again from the daemon, compares the sha256 the card showed and shows workspace, user, channel, thread and body in the confirm dialog; a body over 20 lines shows the head, the total characters and that the whole text is in the chat card. The signature always covers the full text.

### Contract (계약)

The desktop main process, the settings screen and the chat card are built against this; change it here first.

Routes (`/api/v1/lado`, refused on the LAN listener; no CLI or `ao` tool route approves anything):

| Route | Proof | Request → response schema |
|---|---|---|
| `GET /lado/connectors/redirects` | no | → `LadoConnectorRedirects` `{http, https}`: the callback URLs of the daemon now |
| `GET /lado/connectors/{connectorId}/access` | no | → `LadoConnectorAccess` |
| `PUT /lado/connectors/{connectorId}/access` | `connector.access` | `UpdateLadoConnectorAccessRequest` `{receivers, channels?, baseSha256}` → `LadoConnectorAccess` |
| `GET /lado/connectors/slack/drafts?sessionId=` | no | → `ListLadoSlackDraftsResponse` `{drafts}`, oldest first |
| `GET /lado/connectors/slack/drafts/{draftId}` | no | → `LadoSlackDraftEnvelope` `{draft}` |
| `POST /lado/connectors/slack/drafts/{draftId}/approve` | `slack.send` | `ApproveLadoSlackDraftRequest` `{sha256}` → `LadoSlackDraftEnvelope` (state `sending`; the result comes later) |
| `POST /lado/connectors/slack/drafts/{draftId}/decline` | no | → `LadoSlackDraftEnvelope` (state `declined`) |

- `LadoConnectorAccess`: `connectorId`, `name`, `receivers` (`orchestrator`|`all`), `slack`, `identity?` (`LadoSlackIdentity` `{teamId, teamName, userId, userName, checkedAt?}`), `channels` (project id → `LadoSlackChannel[]` `{id, name}`), `blocked` (`LadoBlockedTool[]` `{name, args, reason: not_in_table|missing_args}`), `sha256`. The sha256 covers receivers and channels; a `PUT` names the one it was made from in `baseSha256` and a stale one answers 409 `LADO_CONNECTOR_ACCESS_CHANGED`. A `PUT` that changes nothing needs no proof.
- `LadoSlackDraft`: `id`, `sessionId`, `projectId`, `connectorId`, `connectorName`, `identity`, `channel`, `thread?`, `text` (full), `sha256`, `state`, `detail`, `createdAt`, `expiresAt`, `finishedAt?`. States: `pending` → `sending` → `sent` | `failed` | `unknown`, or `declined` | `expired`. `unknown` is never resent; the card tells the developer to check Slack.
- The existing connector DTOs gain `app?` on `ConnectorRequest` (`LadoConnectorAppRequest` `{clientId, clientSecret?, clearSecret?, redirect: http|https}`; the secret is write-only, an app with an empty `clientId` removes the app, no `app` keeps it) and `lado?` on `ConnectorResponse` (`LadoConnectorInfo` `{receivers, slack, app?: {clientId, secretSaved, redirect, redirectUrl, registeredRedirectUrl?}, identity?}`). `redirectUrl` is the callback of the daemon now for the chosen mode, `registeredRedirectUrl` the one saved with the app info; when the two differ the screen warns and shows both.

Presence (`X-LADO-Presence`, the existing `ladopresence` scheme): main signs the method, the escaped path, the exact body bytes, a nonce and the expiry. The daemon computes the subject from what it stores, so a proof only approves the state the request names:

| Action | Subject | Checked against |
|---|---|---|
| `connector.access` | `connector=<connectorId>;sha256=<sha256 of the new setting>` | the body's receivers and channels |
| `slack.send` | `<draftId>:<draft sha256>` | the stored draft; the body's `sha256` must equal it (409 `SLACK_DRAFT_CHANGED`) |

Main re-reads the draft (`GET …/drafts/{draftId}`) before showing the confirm dialog and refuses with no dialog when its sha256 differs from the card's or the call came from an untrusted window. A body over 20 lines shows the first lines, the total characters and "전체는 채팅 카드"; the signed body still names the full text's sha256.

Errors the screens show: 403 `LADO_PRESENCE_REQUIRED` | `LADO_PRESENCE_INVALID` | `LADO_PRESENCE_EXPIRED` | `LADO_PRESENCE_REPLAYED` | `LADO_PRESENCE_UNAVAILABLE`; 404 `CONNECTOR_NOT_FOUND`, `SLACK_DRAFT_NOT_FOUND`; 409 `SLACK_DRAFT_NOT_PENDING`, `SLACK_DRAFT_CHANGED`, `SLACK_DRAFT_REFUSED` (connector removed, off or moved to another server, identity changed, channel no longer allowed, session no longer receives it, expired); 400 `INVALID_CONNECTOR_RECEIVERS`, `INVALID_CONNECTOR_CHANNELS`; 500 `LADO_CONNECTOR_SAVE_FAILED`. Audit events: `lado.connector.access_changed`, `lado.slack.draft_approved` (ids, channel, sha256 and character count; never the text).

### Limits

- An agent running as the same OS user can read `mcp-connectors.json` itself. This is the same limit every existing connector secret has; this change does not close it.
- An older app that rewrites the file drops the `lado` field, and its connectors are received by all sessions again. Older versions have no limit at all; the rollback note says so.
- Drafts are lost on a daemon restart and never sent.

## Alternatives

- **A separate LADO table for access and drafts.** A migration and a second source of truth for a connector that lives in a JSON file; `ladochrome` shows a file plus a presence proof is enough.
- **Decide Slack by preset id or key.** A renamed key or an imported server would skip the policy; the host cannot be renamed.
- **Forward the original bytes after checking.** Go's JSON decoding ignores key case and takes the last duplicate, so what LADO checked and what Slack reads could differ.
- **Let the screen allow a blocked tool.** It would make one click undo the table's fail-closed rule; the table is fixed in code review instead.
- **Ask for all advertised scopes.** The default of the SDK; a hole in the relay would then reach DMs, search and files with the same token.
- **Keep drafts in the database.** A restart would resend a message whose approval the developer may no longer remember; losing them is safer.
