---
name: lado-browser
description: Open, check and screenshot a web page in this LADO session's own isolated headless browser with `ao lado browser` (the Playwright agent CLI), then save the evidence for verify.
---

# LADO browser

`ao lado browser` runs the official Playwright agent CLI (playwright-cli) in a
browser of this session's own. Its profile, sockets and temporary files live
under AO's data folder (`lado/browser/<key>/`), never in your worktree, your
own Chrome or Claude in Chrome. It is headless; add `--headed` to `open` only
when a display is there.

LADO turns it on for single, part and integration workers only. Elsewhere it
answers "the browser is off for this session's role".

## Sandboxed Codex sessions

A Codex session in accept-edits or auto mode runs in a sandbox: the browser
cannot write its folder outside the worktree or start its daemon, and the
wrapper says so. Do not try to work around it. Write the verify run as
`status: none` with that reason.

## Set up once

```bash
ao lado browser status   # installed version, browser, session folder
ao lado browser setup    # installs playwright-core and Chromium under AO's data folder
```

`setup` needs node 18 or newer and npm, and downloads Chromium once
(about 170 MB). Run it when `status` says the browser is not installed.

## Start the app first

Start the app the way the project's verify skill or instructions say, and
note its URL (for example `http://127.0.0.1:5199`). The browser does not
start anything for you.

## Check a page

```bash
ao lado browser open http://127.0.0.1:5199
ao lado browser snapshot                      # page structure with element refs (e1, e2, ...)
ao lado browser click e3
ao lado browser fill e5 "some text" --submit
ao lado browser type "more text"
ao lado browser press Enter
ao lado browser goto http://127.0.0.1:5199/settings
ao lado browser console error                 # console messages at error level
```

Read the snapshot to find a ref, act on it, then snapshot again to see the
result. `snapshot --filename <abs path>.yml` saves the snapshot to a file.

## Save evidence

Save screenshots and snapshots under your session's artifact folder, in
`lado/verify/`, with absolute paths, then register each one:

```bash
ao lado browser screenshot --filename <artifact dir>/lado/verify/home.png
ao lado browser screenshot --filename <artifact dir>/lado/verify/home-full.png --full-page
ao lado browser snapshot --filename <artifact dir>/lado/verify/home.yml
ao artifact add <artifact dir>/lado/verify/home.png
```

Name the files after what they show, and list them in the verify run's
`attachments`.

## More than one browser

Each session gets one browser named `default`. Open another with a name of
1 to 16 lowercase letters, digits or dashes:

```bash
ao lado browser -s=admin open http://127.0.0.1:5199/admin
ao lado browser -s=admin snapshot
ao lado browser list
```

## Finish

Close what you opened before you report done:

```bash
ao lado browser close
ao lado browser -s=admin close
ao lado browser close-all
```

LADO removes the folder of an ended session once no browser process uses it.

## What the wrapper refuses

- The commands `attach`, `kill-all`, `show`, `install` and `install-browser`.
- The flags `--profile`, `--persistent`, `--extension`, `--cdp`,
  `--endpoint`, `--browser` and `--config`.
- A session name outside `[a-z0-9-]{1,16}`.

These keep the browser off your own Chrome profile, cookies and logins. Put
a negative number after `--`, for example `ao lado browser mousewheel -- 0 -300`.
