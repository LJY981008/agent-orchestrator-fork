---
name: verify
description: Launch this repository's app from the checkout against isolated scratch data and check a change in it - the renderer in dev-web through `ao lado browser`, the daemon API through curl - then save screenshots, console errors and responses as run evidence. Use before a LADO worker opens or updates a pull request, or whenever a UI or API change needs a real check rather than tests alone.
---

# Verify

Check a change in the running app with scratch data only, and leave evidence. Source wins over this file: `frontend/scripts/dev-web.mjs`, `frontend/vite.dev-api.ts`, `frontend/src/renderer/lib/mock-data.ts`.

## 1. Pick the path

| What changed | Do | `run:` status |
| --- | --- | --- |
| Only documents or tests | Stop here | `not_applicable` and a reason |
| Renderer looks that read no API | Sections 2, 4, 5: dev-web without a daemon | `done` |
| Renderer that reads LADO or other API data | Sections 2 to 5: isolated daemon and dev-web | `done` |
| Backend behind an HTTP route | Sections 2, 3, 6: isolated daemon and `curl` | `done` |
| Electron main, preload, IPC, native windows | The `ao-desktop-dev` skill, then section 7 | `done` |
| Backend code with nothing to launch | The `go test` packages that cover it | `status: none`, the reason, the tests run and their result |

Every path that launches something ends with sections 7 and 8.

## 2. Lab folder and the two `ao`s

Run from the repository root. Shell variables do not survive between tool calls, so keep them in a file and start every later command with `. <lab>/env`.

```bash
LAB=$(mktemp -d "${TMPDIR:-/tmp}/aov.XXXXXX")
port() { node -e 'const s=require("net").createServer().listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})'; }
printf 'LAB=%s\nAPI_PORT=%s\nWEB_PORT=%s\n' "$LAB" "$(port)" "$(port)" > "$LAB/env"; cat "$LAB/env"
```

- **Lab daemon:** call it in this one shape only, with the binary built below:
  `env -i HOME="$HOME" PATH="$PATH" LANG=C.UTF-8 AO_DATA_DIR=$LAB/data AO_RUN_FILE=$LAB/running.json AO_PORT=$API_PORT $LAB/ao <command>`.
  Never use the `ao` on PATH for the lab: a worker inherits an `AO_RUN_FILE` that points at the real daemon, and without one the default `~/.ao/running.json` is the real daemon too. Pass no `AO_SESSION_ID` and no tokens.
- **Your session:** call `ao lado browser` and `ao artifact add` with the session's own `ao` and environment, never in the lab shape.

## 3. Isolated daemon

Go must match `backend/go.mod`. When `go` is not on PATH, `$HOME/.ao/desktop/toolchain/go/bin` may have it.

```bash
(cd backend && go build -o "$LAB/ao" ./cmd/ao)
env -i HOME="$HOME" PATH="$PATH" LANG=C.UTF-8 AO_DATA_DIR=$LAB/data AO_RUN_FILE=$LAB/running.json AO_PORT=$API_PORT \
  AO_TMUX_SOCKET_NAME=aov-$API_PORT AO_TELEMETRY_REMOTE=off AO_HARNESS_UPDATE_CHECKS=off \
  AO_ALLOWED_ORIGINS=http://localhost:$WEB_PORT $LAB/ao serve --foreground > "$LAB/daemon.log" 2>&1 &
echo $! > "$LAB/daemon.pid"
curl -sS --retry 30 --retry-delay 1 --retry-connrefused "http://127.0.0.1:$API_PORT/readyz"
```

Give it a scratch project. The id must be `ao-demo`, the project dev-web's sidebar shows. Registering it needs a default branch, and LADO reads `refs/remotes/origin/<branch>`, so the repository gets a bare clone as origin; fetch from it, because LADO's hook refuses a push to main. LADO then lists only repositories whose origin is on GitHub or GitLab, so give origin a placeholder GitHub address last, and do not fetch or push after that. The Branch protection card then says it could not check, as expected.

```bash
git init -q -b main "$LAB/repo"
cp -r --parents .agents/skills/verify .claude/skills/verify "$LAB/repo/"   # shows LADO's verify card as found
git -C "$LAB/repo" add -A
GIT_AUTHOR_NAME=lab GIT_AUTHOR_EMAIL=lab@example.invalid GIT_COMMITTER_NAME=lab GIT_COMMITTER_EMAIL=lab@example.invalid \
  git -C "$LAB/repo" commit -q -m "lab"
git clone -q --bare "$LAB/repo" "$LAB/origin.git"
git -C "$LAB/repo" remote add origin "$LAB/origin.git"
git -C "$LAB/repo" fetch -q origin
git -C "$LAB/repo" remote set-head origin main
git -C "$LAB/repo" remote set-url origin https://github.com/example/ao-demo.git
env -i HOME="$HOME" PATH="$PATH" LANG=C.UTF-8 AO_DATA_DIR=$LAB/data AO_RUN_FILE=$LAB/running.json AO_PORT=$API_PORT $LAB/ao project add --path $LAB/repo --id ao-demo
```

## 4. dev-web

Needs Node 22 or later: check `node -v`, and put a newer Node's `bin` first on PATH when it is older. Never link another checkout's `node_modules` (see `AGENTS.md`).

```bash
(cd frontend && npm run dev:warm -- --skip-prepare)
set -m   # own process group, so section 8 can stop Vite too
(cd frontend && AO_DEV_API_TARGET=http://127.0.0.1:$API_PORT VITE_AO_API_BASE_URL=http://127.0.0.1:$API_PORT \
  exec node ./scripts/dev-web.mjs --port $WEB_PORT --strictPort --host localhost) > "$LAB/web.log" 2>&1 &
echo $! > "$LAB/web.pid"; set +m
curl -sS -o /dev/null --retry 60 --retry-delay 1 --retry-connrefused "http://localhost:$WEB_PORT/"
```

- Without a daemon, leave out both variables: `/api` and `/mux` then answer 502, and those console errors are expected.
- **Mock data stays on with a daemon too.** The project list, session list and session screens come from `mock-data.ts`. Only screens that read the API themselves, such as the LADO cards, show real data.

## 5. Check the screen

```bash
ao lado browser status      # run `ao lado browser setup` once when it is not installed
ao lado browser open "http://localhost:$WEB_PORT/"      # localhost, the allowed origin, not 127.0.0.1
ao lado browser goto "http://localhost:$WEB_PORT/#/projects/ao-demo/settings"
ao lado browser snapshot --filename "$LAB/page.yml"      # read this file for the refs
ao lado browser click <ref>
ao lado browser hover <ref>      # scrolls the element into view for a screenshot
```

- Routes are hash paths. `#/projects/ao-demo/settings` only opens the project settings modal: find the LADO item on its left in the snapshot and `click` its ref to reach the LADO cards. `#/settings` is the app's settings.
- The first load takes a few seconds: while the snapshot lacks what you look for, snapshot again. A blank page with `ERR_NETWORK_CHANGED` console errors needs `ao lado browser reload`.
- Snapshot, act, snapshot again: refs change after each action. Check the states you changed, not only that the page loads.
- The `lado-browser` skill your instructions name has every browser command. When `ao lado browser` is missing or off for the session's role, open the page with `ao preview <url>` instead.

## 6. Check the API

```bash
curl -sS "http://127.0.0.1:$API_PORT/api/v1/lado/projects/ao-demo/verify-skill"
```

Call the routes you changed, a failing case included, and save each response as `lado/verify/<name>.json`.

## 7. Record

```bash
OUT="$AO_DATA_DIR/artifacts/$AO_SESSION_ID/lado/verify"; mkdir -p "$OUT"
ao lado browser screenshot --filename "$OUT/<screen>.png"
ao lado browser console error > "$OUT/console-errors.txt"
ao artifact add "$OUT/<screen>.png"      # once per file
```

Look at each screenshot, and explain each console error. The mock data always causes some: 404s for `docs-site`, `demo-*` sessions and `pr-preview`, and a blocked request to the cloud API. Any other one needs a reason. Then fill `run:` in the evidence file: `status`, `skill: .claude/skills/verify/SKILL.md`, `steps`, `result`, and `artifacts` as `lado/verify/<file>`.

## 8. Clean up

```bash
ao lado browser close-all
kill -TERM -- "-$(cat "$LAB/web.pid")"
kill -TERM "$(cat "$LAB/daemon.pid")"
timeout 30 bash -c 'while kill -0 "$0" 2>/dev/null || kill -0 -- "-$1" 2>/dev/null; do sleep 1; done' "$(cat "$LAB/daemon.pid")" "$(cat "$LAB/web.pid")"
rm -rf "$LAB"
git status --porcelain      # nothing the check left behind
```

Stop only the PIDs you saved. Never use `pkill -f`: it also matches your own shell and other sessions.
