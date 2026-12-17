# `onism serve`: local web app API (v1)

`onism serve` runs ONISM's web app, on **127.0.0.1:8787 only** (the Android app uses port 8797 on the phone itself). All decryption and clipboard work happens in the Go process; the page never sees keys, and sees secret values only through an explicit "reveal".

## Auth and safety

- Every `/api/*` request needs `Authorization: Bearer <token>`. The token is random, stored in `$VAULT_HOME/serve.token` (0600), and stays the same across restarts so the home-screen app keeps working.
- `onism serve --open` opens `http://127.0.0.1:8787/#code=<code>`. The code works once, for a minute: the page trades it for the token (`POST /signin {"code"}` → `{"token"}`), saves that to `localStorage["vault.token"]` and removes the hash with `history.replaceState`. A browser's address is visible to other users of the computer (`ps`), so the token is never in it. `POST /signin/new` with the token makes a code.
- `#token=<token>` works too (`onism serve --print-url`, and the Android app). It is printed only to a terminal.
- On Linux, only connections from the same user and from root are accepted (`/proc/net/tcp`).
- `GET /healthz?c=<challenge>` answers `HMAC-SHA256(token, "vault-healthz:" + challenge)`: proof that this is the vault's own server.
- The `Host` header must be `127.0.0.1:<port>`, `localhost:<port>`, or one of the config's `serve_hosts`, which blocks DNS rebinding. Other apps on the phone can reach the port but don't have the token.
- To reach it from your other devices, keep it on 127.0.0.1 and put a private HTTPS proxy in front, e.g. `tailscale serve --bg --https=8787 http://127.0.0.1:8787`, then add `serve_hosts = ["<name>.<tailnet>.ts.net:8787"]` to `~/.config/vault/config.toml`.
- Responses send `Cache-Control: no-store`.

## Errors

Non-2xx responses carry `{"error": "human message", "code": "<code>"}`:

| HTTP | code | meaning / page behaviour |
|---|---|---|
| 401 | `unauthorized` | Missing or bad token. Show how to open the app: `onism serve --open`. |
| 423 | `locked` | The default group is locked. Show the lock screen. |
| 403 | `wrong_passphrase` | Unlock failed. |
| 404 | `not_found` | No such item. |
| 422 | `needs_secret` | `/api/add` needs a password or value. Extra fields: `secret_label` (e.g. "Password"), `optional` (bool; true means it may be skipped, as for a server). |
| 400 | `bad_request` | Message explains (bad date, unknown @where, …). |
| 409 | `ambiguous` | — |
| 500 | `error` | — |

## Item object

```json
{ "id": "owapm5jikac6qt7n", "short": "owapm5",
  "workspace": "studio", "project": "acme", "where": "studio/acme",
  "type": "note|meeting|login|server|env|reminder|link",
  "title": "cPanel", "tags": ["hosting"],
  "due": "2026-11-26T10:00:00+06:00", "done": false, "overdue": false,
  "updated": "2026-11-25T23:08:29+06:00", "conflict": false, "version": "3f9c2a7d1e0b4c55",
  "fields": [ {"k":"user","v":"acmeadmin"}, {"k":"pass","secret":true} ],
  "body": "markdown (only on /api/item and in today.logs)" }
```

Secret field values are **never** included; use `/api/copy` or `/api/reveal`.

Lists (everything except `/api/item` and today's `logs`) carry `snippet` instead of `body`: a one-line plain-text preview for notes, meetings, reminders and links (a log's latest line), never for logins, servers or env. `tasks_open` / `tasks_done` count Markdown tasks (`- [ ]` / `- [x]`) in the text. `overdue` is never set on a meeting: a meeting is "on" for an hour after it starts, then simply past.

## Endpoints

| Method | Path | Body / query | Response |
|---|---|---|---|
| GET | `/api/state` | | `{"initialized":true,"locked":false,"groups":[{"name":"daily","unlocked":true}],"default":"mobileapp","device":"8074…","lock_minutes":15,"sync":{"configured":true,"last_sync":"RFC3339 or empty","error":""},"version":"2.4.0","build":"<git describe>","app":false}` (never 423; `app` is true in the phone app) |
| POST | `/api/unlock` | `{"passphrase":"…","group":"daily"}` (group optional) | state |
| POST | `/api/lock` | `{}` | state |
| GET | `/api/workspaces` | | `{"workspaces":[{"name":"agency","group":"daily"}],"aliases":{"mobileapp":"agency/mobileapp"},"default":"mobileapp"}` |
| GET | `/api/today` | | `{"date":"2026-11-26","due":[Item…],"meetings":[Item…],"logs":[Item+body…],"recent":[Item…]}`: `due` is reminders in the next 24h plus overdue ones, not done; `meetings` the next 6 meetings within 7 days that are not over; `logs` today's log notes; `recent` the 6 most recently updated. Also `renewals` (those within 30 days, as in `/api/renewals`), `renewal_count` and `renewal_totals`; from 5 AM to 2 PM `summary` (as `/api/summary`) when there's something in it |
| GET | `/api/summary` | | the morning summary: `{"date","since","title","body","lines":[{"kind":"claude\|trouble\|down\|expiry\|meeting\|due\|late\|renewal","text"}],"empty"}`. Overnight is since 6 PM yesterday. `onism summary --json` gives the same while locked (renewals then come from the agenda's notices) |
| GET | `/api/items` | `?q=words&where=acme&type=login&tag=ui&all=1&sort=created` | `{"items":[Item…],"total":N}` (at most 500) ranked by relevance when `q` is set, else by most recently updated (`sort=created`: most recently added); done items only with `all=1` |
| GET | `/api/facets` | | `{"total":47,"places":[{"name":"agency/mobileapp","count":12}…],"tags":[{"name":"hosting","count":8}…],"types":{"note":28,"meeting":8}}`, most used first. For the library's filter chips. |
| GET | `/api/days` | `?from=2026-11-01&to=2026-12-06` (at most 62 days) | `{"from","to","days":[{"date":"2026-11-26","scheduled":[Item…],"logs":[Item…],"added":[Item…]}…]}`, only days with something. `scheduled`: meetings and reminders at a time that day, by time (done ones included). `logs`: that day's work-log notes. `added`: other items created that day. |
| POST | `/api/edit` | `{"id":"…","title":"…","body":"…","when":"2026-11-27T10:00","tags":["ui"],"done":false,"fields":[{"k":"user","v":"x"}],"secret":{"k":"pass","v":"…","generate":false}}`, every key but `id` optional | `{"item":Item+body,"generated_copied":false}`. `body` is the full text as shown (appended lines are folded in). `when`: a `datetime-local` value or capture words (`fri 15:00`); `""` clears. `fields` replaces the non-secret fields (secret ones stay); a secret-looking name there is refused. `secret` sets one secret field, or a generated password that is copied to the clipboard. Send the item's `version` as `"version"` and a save made from an older state is refused with 409 `changed` (an older page may send `updated` instead). On an item in conflict, an edit builds on the shown version and keeps the other. |
| GET | `/api/versions` | `?id=…` | `{"id","conflict","version","versions":[{"entry","time","op","shown","title","body","fields":[{"k","v"} or {"k","secret":true,"same":bool}]}]}`: the versions of an item in conflict; secret values never leave the engine, only whether they differ from the shown one. |
| POST | `/api/resolve` | `{"id":"…","keep":"<entry>","version":"…"}` | `{"ok":true}`: keeps that version and drops the others (409 `changed` if the item moved on since `version` was read). |
| POST | `/api/touch` | `{}` | `{"ok":true}`: counts as use, so the auto-lock waits (the page sends it while someone types in a long edit). GET requests with the header `X-Onism-Bg: 1` (the page's timers) read without counting as use. |
| POST | `/api/rm` | `{"id":"…"}` | `{"deleted":"<id>","title":"…"}`. The page asks twice first. |
| GET | `/api/item` | `?id=<id or prefix>` | Item with `body` |
| POST | `/api/copy` | `{"id":"…","field":"pass"}` (field optional: first secret, else url, else text) | `{"copied":"pass","title":"cPanel","clears_in":20}`. The value goes on the **device** clipboard (Termux or Wayland) and auto-clears. |
| POST | `/api/reveal` | `{"id":"…","field":"pass"}` | `{"value":"…"}`. The page shows it for 15 s, then masks it again. |
| POST | `/api/totp` | `{"id":"…","copy":false}` | `{"code":"123456","remaining":17,"period":30,"clears_in":20}`: the current 2FA code from the login's secret `totp` (or `otp`) field. The key itself is never sent. `copy` on a laptop puts the code on the clipboard; the app copies it itself. |
| GET | `/api/autofill` | `?domain=github.com` or `?app=com.bank.app`, optional `&q=words` | `{"items":[{"id","title","user","where","has_totp","matched"}]}`: logins saved for that site (or its subdomains) or that app, and logins of the same well-known site (internal/sites: its other domains and apps, or a login named after it), best match first; with `q`, a search over every login, `matched` telling which fit. Browsers are never matched as apps. No secrets. |
| GET | `/api/sites` | `?q=words` | `{"yours":[…],"common":[…]}`: the website picker. Each `{"key","name","url","domain","also","apps","count"}`; `yours` from the person's logins (no secrets), `common` from the built-in list (internal/sites). |
| GET | `/api/sites/check` | | `{"issues":[{"id","title","where","problem","suggest"}],"fixable":[fix],"fixed":[fix]}`; a fix is `{"id","title","where","key","before","after"}`. |
| POST | `/api/sites/fix` | `{"ids":[…]}` (empty: all) | Applies the unambiguous website fixes (also done after each unlock: `fixed_websites` in the unlock answer). `{"fixed":[fix]}`. |
| POST | `/api/sites/undo` | a fix | Puts that address back if it wasn't changed since. |
| POST | `/api/sites/use` | `{"ID":"…","URL":"…"}` | Gives a login without a website that address. |
| POST | `/api/ssh` | `{"id":"…"}` | A server item: laptop opens a terminal with `ssh -p PORT -- user@host` and copies a saved password (`password_copied`, `clears_in`); the app gets `{"uri":"ssh://user@host:port"}` to open in an SSH app. Host/user/port are checked strictly (no `-` options); 400 otherwise. |
| POST | `/api/autofill/values` | `{"id":"…"}` | `{"title","user","pass","otp"}` for the login the person tapped (Android autofill). |
| POST | `/api/autofill/save` | `{"domain":"…"` or `"app":"…", "user":"…","pass":"…","dry":true}` | Android "Save to ONISM". With `dry`: `{"action":"new"\|"update"\|"same","id","title","user"}` (update: a login there with that username, or the only one). Without: `id` updates that login's password; no `id` saves a new login (`title`, `user`, `url=https://domain` or `app=`). Returns `{"item":Item}`. |
| POST | `/api/health/breach` | `{}` | `{"checked":5,"leaked":[{"id","title","type","where","count"}],"at"}`: passwords found in Have I Been Pwned's leaked lists (only 5 hex characters of each SHA-1 are sent). Offline: 200 `{"error":"…"}`. |
| POST | `/api/autofill/remember` | `{"id":"…","domain":"…"}` or `{"id":"…","app":"…"}` | Adds `url2…` or the `app` field so the login matches there next time. 400 for a browser package. |
| POST | `/api/add` | `{"line":"@acme login cPanel user=x","secret":"…","generate":false}`, or instead of `line` a form: `{"form":{"type":"reminder","where":"webshop","title":"…","body":"…","when":"tomorrow 10:00","tags":["x"],"fields":[{"k":"user","v":"…"}]},"secret":"…","skip":false}`. Form values are taken as typed (no @, #, ! or k=v parsing); `where` may be a project name; a note with no title uses its first line. A login may also send `"totp":"<2FA key or otpauth:// link>"` (refused with 400 if it can't make codes). | 201 `{"item":Item}`, or 422 `needs_secret` |
| POST | `/api/archive` | `{"where":"webshop","undo":false}` | `{"changed":3}`: archives (or brings back) every item in a place. Single items: `/api/edit {"pinned":true}` / `{"archived":true}`. Archived items are left out of lists (`/api/items?archived=1` lists only them; `all=1` includes them), days, today and reminders; `/api/places` lists fully archived projects under `archived`. `/api/today` returns `pinned`. |
| GET | `/api/places` | | `{"places":[{"path":"agency/webshop","short":"webshop","count":3,"last":"…","project":true}…],"default":"mobileapp"}`: workspaces, projects in use and aliases, most recently used first. |
| POST | `/api/log` | `{"line":"@mobileapp deployed staging"}` (@where optional → default), or `{"where":"webshop","text":"…"}` (text as typed) | `{"item":Item+body}` |
| POST | `/api/append` | `{"id":"…","text":"…"}` | `{"item":Item+body}` |
| POST | `/api/done` | `{"id":"…","undo":false}` | `{"item":Item}`. A renewal that comes back (field `renew`: `week`, `month`, `quarter`, `year`) moves to its next date instead: `{"item","renewed":true,"prev","next"}`. Send `"due"` (the date the page showed) and it moves only from that date; otherwise `{"item","stale":true}` (a second tap, or paid on another device). Undo of a move: `{"id","undo":true,"prev":"<the prev it returned>"}` |
| GET | `/api/renewals` | | `{"items":[{"id","title","where","due","renew","amount","remind","domain","days","overdue"}],"totals":[{"currency","month","year"}]}`: reminders with a `renew` field, soonest first |
| POST | `/api/sync` | `{}` | `{"pushed":3,"pulled":5,"error":""}` |

`line` uses the same capture syntax as the CLI: `@where`, a type word, `!when` (`!tomorrow 10:00`, `!mon`, `!+2h`, `!25/12`), `#tag`, `k=v` fields, and `-- body`. Inline secrets (`pass=…`) are rejected.

## Servers (SSH)

Plain `/api` endpoints (fast, onism lock held):

| Method | Path | Body / query | Response |
|---|---|---|---|
| GET | `/api/sshkey/list` | | `{"keys":[{"id","title","public_key","fingerprint","servers":[titles]}]}` |
| POST | `/api/sshkey/generate` | `{"title","where"}` | ed25519 key saved as an `sshkey` item: `{"item","public_key","fingerprint"}` |
| POST | `/api/sshkey/import` | `{"title","key","passphrase"}` | the same; the key is stored without its passphrase |
| POST | `/api/sshkey/use` | `{"server","key"}` (`key` empty: none) | sets the server's `identity` field |
| POST | `/api/server/field` | `{"id","k","v"}`, `k` one of `forwards`, `claude_dir`, `monitor` (`off`), `alert_disk`, `alert_mem`, `alert_cpu` (`""` usual, `"off"`, or 1–100), `term_theme`, `term_font` (a short name, `""` to clear), `personal` (`on` or `""`: one of your own computers, which can be shut down), `vnc_port`, `vnc_user`, `vnc_pass` (its screen; the password is stored as a secret and not sent back) | `{"item"}`. `onism_release` ("ONISM 2.4.0 https://github.com/…", the newest phone build) is set by a laptop on its own item |
| POST | `/api/import?kind=servers` | body = the text: an OpenSSH config, a CSV with a heading line, or one server a line; `&where=` a place | `{"added","skipped","keys","warnings":[…]}`; git hosts and servers already present are skipped |
| POST | `/api/import?kind=sshlocal` | no body; `&keys=1` also saves the key files as `sshkey` items | the same, from this computer's `~/.ssh/config`; refused in the phone app |
| GET | `/api/monitor/status` | | `{"servers":[{"id","title","host","keyed","status","history","limits":{"disk","mem","cpu"}}],"sites":[…],"ran","has_key","claude":[sessions],"claude_servers":[ids]}`. `history`: up to 288 points over 24 hours, `{"t","up","cpu","mem","disk","load","ms"}` (the highest in each slot). A Claude session has `in_tmux` and `resumable` |
| POST | `/api/monitor/watch` | `{"id","on"}` (a login or link) or `{"url"}` (a new link) | watch a website |

`/api/x/…` endpoints talk to servers, so they can take seconds; they run outside the API lock (same bearer token). SSH errors: 409 `unknown_host` (`addr`, `fingerprint`, `key`, `key_type`: ask, then `ssh/trust`), 409 `host_changed` (hard stop), 400 `ssh_auth`, 502 `ssh_failed`.

| Method | Path | Body / query | What |
|---|---|---|---|
| POST | `/api/x/ssh/test` | `{"id"}` | log in once: `{"ok","target","server"}` |
| POST | `/api/x/ssh/trust` | `{"id","key"}` | trust the identity on this device and save it on the item (`hostkey`) |
| GET | `/api/x/ssh/known` | | trusted identities on this device |
| POST | `/api/x/ssh/forget` | `{"id"}` or `{"host"}` | forget an identity |
| POST | `/api/x/term/open` | `{"id","kind":"tmux\|shell\|claude\|attach\|cmd","dir","cmd","name","cols","rows"}` | `{"sid","ticket","title","kind","tmux"}` |
| GET | `/api/x/term/list` | | `{"sessions":[…],"forwards":[…]}` |
| POST | `/api/x/term/ticket` | `{"sid"}` | a new one-time ticket (30 s) |
| POST | `/api/x/term/leave-scroll` | `{"id","tmux"}` | take that tmux session out of its scroll mode, if it's in it (before typing after a scroll back) |
| POST | `/api/x/term/close` | `{"sid"}` or `{"all":true}`; `{"sid","end":true}` or `{"end":true,"id","tmux"}` | closes the tab; `end` also ends its tmux session on the server (if the server can't be reached the tab still closes and the answer has `"not_ended":"<why>"`) |
| POST | `/api/x/domain/expiry` | `{"domain":"example.com"}` | asks RDAP when the domain ends: `{"ok":true,"domain","expires"}` or `{"ok":false,"message"}` |
| WS | `/term/ws?t=<ticket>` | | binary frames: terminal bytes both ways; text frames: JSON `{"t":"resize","cols","rows"}` from the page, `{"t":"ready","tmux"}` and `{"t":"exit","msg"}` from the server. Same-origin only; a ticket works once. |
| POST | `/api/x/vnc/open` | `{"id"}` | the computer's screen: `{"ok":true,"sid","ticket","title","wayvnc","port","ports","user","pass"}` (`user` and `pass` are the VNC server's saved login, only when `wayvnc` is false), or `{"ok":false,"needs_setup":true,"message","command"}`. With no `vnc_port` on the item it starts `wayvnc` there (Hyprland, Sway…) for this viewer only, else uses the first VNC port that listens |
| POST | `/api/x/vnc/output` | `{"sid"}` | the computer's next monitor (wayvnc only) |
| POST | `/api/x/vnc/sound` | `{"sid","opus":true}` | plays an open screen's sound: `{"ok":true,"ticket","opus"}` (`opus` false: plain samples, because the page can't play Opus or the computer has no ffmpeg), or `{"ok":false,"needs_setup":true,"message","command"}`. A new call ends the one before |
| WS | `/vnc/sound?t=<ticket>` | | the sound, 48 kHz stereo: each binary message is one Opus packet, or 20 ms of 16-bit samples. Ends with the socket or the screen |
| WS | `/vnc/ws?t=<ticket>` | | the VNC stream, binary both ways. Same-origin only; a ticket works once and for 30 s. The screen (and its wayvnc) ends with the socket |
| POST | `/api/x/web/open` | `{"id","port":3000}` | `{"url":"http://127.0.0.1:3000/","forwards":[…]}`: opens a website the server runs only on localhost, through an SSH tunnel to a free port on this device (the same number when it is free); a second call for the same site reuses the tunnel. The sites themselves come in a server's stats as `web` (`[{"port","proc","pid","dir","public","addr"}]`) and `web_known` (false: its monitor key runs an older command), and `home` (the monitor user's home folder, to match a site's `~/…` folder with a Claude session's absolute one). A site started in a project folder since the last check comes as an alert `{"kind":"web_start","server","port","cwd","url"}` (`url` only when it opens straight over the network). |
| POST | `/api/x/fwd/start` | `{"id","rule":"5432:localhost:5432"}` or `"rule":"R:8080:localhost:3000"` | local: listens on this device's 127.0.0.1 only. `R:` remote: the server listens on its own 127.0.0.1 and connections come to this device (`url` is empty). Ports below 1024 and ONISM's own are refused |
| POST | `/api/x/fwd/stop` | `{"id"}` | |
| POST | `/api/x/snippet/run` | `{"command","servers":[ids],"login":false}` | `{"results":[{"id","title","code","output","error","truncated","ms"}]}` (60 s, 256 KB each) |
| POST | `/api/x/server/docker`, `services`, `security` | `{"id"}` | containers / units / `{"security":{…findings},"key_login"}` |
| POST | `/api/x/server/docker-action` | `{"id","name","action":"start\|stop\|restart"}` | |
| GET | `/api/x/files/ls`, `read`, `get` | `?id=&path=` | list / text (≤ 1 MB) / download |
| POST | `/api/x/files/put` | `?id=&path=<folder>&name=`, body = the file | upload (written to a temporary name, then renamed) |
| POST | `/api/x/files/write`, `mkdir`, `rename`, `rm`, `chmod` | `{"id","path","text","was","to","recursive","mode"}` | `was` (write): the `sum` that `read` gave. If the file is another one by now: 409 `file_changed`. Without it the file is replaced. |
| POST | `/api/x/monitor/live` | `{}` or `{"ids":[…]}` | a quick look over connections that stay open; nothing is saved and no alert is raised; works while locked: `{"servers":[status…],"at"}` (each status as in `/api/monitor/status`, with its `id`) |
| POST | `/api/x/server/processes` | `{"id"}` | `{"procs":[{"pid","user","name","cmd","cpu","mem","rss","age","start"}],"cores","total"}`; CPU is measured over one second |
| POST | `/api/x/server/kill` | `{"id","pid","start","force"}` | stops the process only if its start time still matches: `{"ok"}`, `{"ok","gone":true}` or `{"ok":false,"sudo":true,"message"}` |
| POST | `/api/x/monitor/run` | `{}` or `{"claude":true}` | check now: `{"alerts":[{"key","title","body","urgent","kind","server","tmux","pane","cwd"}]}` |
| POST | `/api/x/monitor/enable` | `{"id"}` or `{"id","off":true}` | install (or remove) the read-only monitor key |
| POST | `/api/x/sshkey/install` | `{"server","key"}` | add a key to the server's authorized_keys, use it, check a key-only login (`verified`) |
| POST | `/api/x/claude/setup` | `{"id"}` or `{"id","off":true}` | hook script + `~/.claude/settings.json` hooks (`hooks_added`), and claude-in-tmux with its `~/.bashrc` block (`tmux`: `installed`, `already` or `skipped:<reason>`). `off` takes all of it out and sets `claude=off` |
| POST | `/api/x/claude/continue` | `{"id","session","dir"}` | `{"tmux"}`: `claude --resume <session>` in a new tmux session in `dir` |
| POST | `/api/x/claude/send` | `{"id","pane","tmux","text"}` or `"key":"allow\|deny\|interrupt"` | typed into Claude's tmux pane |
| POST | `/api/x/claude/start` | `{"id","dir","prompt"}` | `{"tmux"}`: Claude on a task in a new tmux session (the prompt goes through a file, never the shell) |
| POST | `/api/x/power/check` | `{"id"}` | only for an item with `personal=on` (else 400): `{"claude":[busy sessions],"tmux":[names],"users":[…],"repos":[{"dir","branch","changed","unpushed","last"}],"scheduled":unix or 0,"sched_kind","self"}` |
| POST | `/api/x/power/off`, `power/cancel` | `{"id"}` | `shutdown -h +1` / `shutdown -c` there: `{"ok":true,"at"}`, or `{"ok":false,"needs_setup":true,"message"}` when logind wants an admin password |
| POST | `/api/x/power/setup` | `{"id"}` | writes the polkit rule to `~/.local/share/onism/49-onism-power.rules` there: `{"command"}` (the `sudo install …` to type in its terminal) |
| GET | `/api/x/update/status[?check=1]` | | `{"app","on","available","info":{"checked","current","latest","local","behind","ahead","dirty","branch","src","url","error"}}`; on a laptop also `"source"` (built with make), `"running"`, `"run":{"steps","state":"running\|done\|failed\|stopped","failed","tail"}`, `"restart"` (installed, but this process still runs the old version) and, for a downloaded copy, `"blocked"` (why it can't install by itself, or `""`). `check=1` asks now; otherwise the phone app and a downloaded copy ask GitHub when the last check is 6 hours old. With `"on":false` nothing is asked |
| POST | `/api/x/update/setting` | `{"on":false}` | this device's "Check for updates" (`check_updates` in config.toml): `{"on"}` |
| POST | `/api/x/update/run` | `{}` | starts the update. A copy built with make: git pull --ff-only, make test, backup, make install, as the `onism-update` systemd user job. A downloaded one: steps `download`, `verify` (signature, version, checksum), `backup`, `install` (the old program stays as `onism.old`) and, when the `vault-serve` service runs it, `restart`. 400 with the reason when checks are off, the source folder has local work, nothing is new, or one is running |
| POST | `/api/x/claude/repos`, `diff`, `git`, `usage` | `{"id"}`, `{"id","dir"}`, `{"id","dir","action":"commit\|commit_push\|push\|discard","message"}`, `{"id"}` | |

## Static files

`GET /` serves `index.html`. The page, script, styles, manifest, service worker, icons and fonts are embedded from `internal/serve/web/`.
