# ONISM: format, key and sync specification (v1)

ONISM was first called `vault`. File names, key names and environment variables still use that name, because changing them would break existing data.

Status: v1, implemented: storage, CLI, R2 sync (self-healing, forged-key-file safe), reminders, the web app, the Android app, `onism rekey`, and encrypted backups (`onism export` / `onism import`).

## 1. Goals and non-goals

- One tool for notes, credentials, server logins and reminders, for one person's Linux computers and Android phones.
- Local-first: every device holds the full encrypted log and works offline.
- Nothing readable leaves a device. The sync hub (Cloudflare R2) only ever stores ciphertext plus the minimum metadata needed to sync.
- No invented cryptography: Argon2id and XChaCha20-Poly1305 from `golang.org/x/crypto`.
- Not a goal: sharing with other people, or recovery without the passphrase.

## 2. Key hierarchy

```
passphrase ──Argon2id(salt, t=3, m=128 MiB, p=1)──► KEK      (never stored)
KEK ──XChaCha20-Poly1305──► GMK  (group master key, random 32 bytes)
GMK ──XChaCha20-Poly1305──► WK   (one random 32-byte key per workspace)
WK  ──XChaCha20-Poly1305──► entries of that workspace
```

- **Groups** have one passphrase each. `daily` is the normal one and holds `personal` and `work` after `onism init`. You can add others, for example `high` for production and super-admin logins (`acme-prod`). Unlocking `daily` reveals nothing about `high` except that it exists.
- **Workspaces** are per company or client. Each has its own key, so a future "share one workspace" or "drop one client" only touches that key.
- **Passphrase change** rewraps the GMK only. WKs and entries are untouched. Other devices take the new file through `group.pending.json` (§6).
- **KDF floor:** reading a key file with Argon2 memory below 64 MiB is refused, so a tampered file cannot downgrade the KDF.

### Key files (synced; ciphertext only)

`keys/<group>/group.json`, which changes only on passphrase change:

```json
{ "v": 1, "group": "daily",
  "kdf": { "alg": "argon2id", "t": 3, "m": 131072, "p": 1, "salt": "<b64 16B>" },
  "nonce": "<b64 24B>", "gmk": "<b64 ciphertext>", "rev": 1, "auth": "<b64 32B>" }
```

AD for the GMK is `"vault/gmk/v1|" + group`. `auth` is `HMAC-SHA256(GMK, "vault/group-auth/v1|" ‖ JSON of the file without auth)`. It lets a device that holds the GMK tell a genuine passphrase change from a file forged with a leaked bucket token (§6).

`group.pending.json` (local only, never synced) holds a newer `group.json` from the bucket that this device could not check because the group was locked. See §6.

`keys/<group>/ws-<id-hex>.json` is written once and never modified:

```json
{ "v": 1, "id": "<32 hex>", "group": "daily", "nonce": "<b64>", "ct": "<b64>" }
```

`ct` decrypts to `{"name": "...", "key": "<b64 32B>", "created": <unix>}`. Its AD is `"vault/ws/v1|" + group + "|" + id`. Workspace **names are encrypted**; only the random id is visible. Because each workspace is its own immutable file, two devices adding workspaces at the same time never conflict.

`keys/<group>/retired-<old id-hex>.json` is written once by `onism rekey` (§4a): `{"v":1, "old": "<32 hex>", "group": "...", "nonce", "ct"}`, sealed with the GMK under AD `"vault/retire/v1|" + group + "|" + old`. A file that fails to authenticate is ignored.

## 3. Entry file (`.ve`)

Path: `log/<device-hex>/<seq>.ve`. `device-hex` is the 8 random bytes in `device.json`. `seq` is that device's counter, starting at 1 and zero-padded to 10 digits, so lexical order equals numeric order.

```
offset  size  field
0       4     magic "VLT1"
4       1     version 0x01
5       16    workspace id (random; selects the WK; lets locked workspaces be skipped unread)
21      24    nonce
45      n     XChaCha20-Poly1305 ciphertext + 16-byte tag
```

- **AD** = bytes 0..44 ‖ device id (8) ‖ seq (uint64 BE). The entry's position is authenticated, so renaming a file, moving it to another device's folder, or replaying it fails to decrypt.
- **Plaintext** = `uint32 BE length` ‖ JSON payload ‖ zero padding to a multiple of **256 bytes**. Sizes therefore don't reveal "a password" versus "a long note".
- **Entry id** = `<device-hex>-<seq>`. It comes from the position and is never stored.

### Payload

```json
{ "op": "put|del|append",
  "id": "<item id>",
  "prev": ["<entry id>", ...],     // put/del: the heads this supersedes
  "absorb": ["<entry id>", ...],   // put: append entries folded into this body
  "ts": 1764090000000,             // unix ms, informational and for ordering
  "item": { ... },                 // put
  "text": "..." }                  // append
```

### Item

```json
{ "type": "note|meeting|login|server|env|reminder|link",
  "project": "mobileapp", "title": "...", "body": "markdown",
  "fields": [{"k":"user","v":"admin"}, {"k":"pass","v":"…","s":true}],
  "tags": ["hosting"], "due": "2026-11-26T10:00:00+06:00", "done": false }
```

- A `meeting` uses `due` as its start time and is never overdue: it is "on" for an hour after it starts, then past. New meetings get a body template (Agenda, Notes, Action items as Markdown tasks). `with` and `url` are ordinary fields.
- Item ids are 10 random bytes in base32, 16 characters long. People see a 6-character prefix.
- A daily log note uses a **derived** id, `sha256("log" ‖ workspace name ‖ project ‖ date)`, so every device writes to the same note. The name (not the id) is used so the note keeps its id when the workspace is re-keyed.

## 4. Replay ("materialize")

For each (workspace, item id):

1. `put` and `del` entries form a graph through `prev`. **Heads** are entries that no other entry lists in `prev`.
2. If any head is a `put`, the item is alive. The `put` head with the greatest `(ts, entry id)` is shown.
3. If heads differ (two devices edited without seeing each other), the item is flagged as a **conflict**. Nothing is lost: `onism resolve` writes a new `put` or `del` whose `prev` lists all heads. Identical heads, such as two devices creating the same log note, are not a conflict.
4. If every head is a `del`, the item is deleted.
5. `append` entries are shown after the body in `(ts, entry id)` order, unless some `put` lists them in `absorb`. Appends commute, so lines added on a phone and a computer never conflict.

This is a grow-only log: devices never rewrite or delete each other's files, so sync never has merge conflicts at the file level.

## 4a. Rekey (`onism rekey <workspace>`)

The log is append-only, so a changed password's old value stays in it, encrypted with the workspace key. Rekey makes old versions unreadable, even to someone who later gets the passphrase and a copy of the bucket, by destroying that key.

On the re-keying device (after a sync):

1. Create a new workspace key file with the same name.
2. **Snapshot**: for each live item, write one `put` per current head (a conflict stays a conflict) and one `append` per line not folded into a body, keeping item ids and timestamps. Deleted items and superseded versions are not copied.
3. Write `retired-<old>.json` with: `new` (new id), `frontier` (per device, the highest seq up to which this device had every entry), `extra` (entry ids it had beyond a gap), `map` (old head/append entry id → id of its copy), `ts`.
4. Delete the old `ws-<old>.json` here, then sync: the retirement and new key go up, and the old key file is deleted from the bucket.

On every other device, at its next unlock (the GMK is needed to verify the retirement):

5. Its **own** entries in the old workspace that the re-keying device did not have (outside `frontier`/`extra`) are copied into the new workspace in seq order, with `prev`/`absorb` rewritten through `map`. Each device moves only what it wrote, so nothing is copied twice, and no entry is lost as long as its author still exists.
6. It deletes its copy of the old key. Any device that can verify the retirement also deletes the old key from the bucket if it is still there, and never pulls it back.

**Deleting a workspace** (Settings → Advanced → Places → Delete) is a retirement with an empty `new`, empty `frontier` and `map`: there is no replacement, so steps 1–2 and 5 are skipped and every device just deletes the key (step 6). Entries anyone wrote there become unreadable everywhere. Older app versions that don't know this case leave the key file in place but already hide the workspace, because it has an authentic retirement.

**Renaming a workspace** is a re-key (steps 1–6) whose new key file carries the new name.

Old entry files stay in the log and the bucket as unreadable ciphertext; they are never deleted (that would break the "never overwrite" rule). Backups made before the rekey still hold the old key: replace them.

## 4b. Trash

A `del` keeps the item's history, so its last `put` is still readable: deleted items within 30 days show in the trash. **Restore** writes that last version again as a `put` whose `prev` are the `del` heads. **Empty trash** writes a `del` with `"purge": true` over the heads; a purged item leaves the trash (its entries stay in the log until the workspace is re-keyed or deleted).

## 4c. Attachments

An item lists its files as `{"id", "name", "mime", "size"}` (`files` in the item). Each file is one object, written once: `files/<ws id hex>/<blob id hex>.vf` locally and `v1/files/...` in the bucket. Layout: `"VLF1"`, version `0x01`, ws id (16), blob id (16), nonce (24), then XChaCha20-Poly1305 with the workspace key over: 8-byte length, the bytes, zero padding to a multiple of 4096; AD = the 37 header bytes. Sync uploads files the bucket lacks and downloads files the device lacks (If-None-Match, never replaced). A rekey/rename copies every file of the old workspace under the new key with the same ids. Removing a file from an item keeps the object (older versions and the trash may still point at it). Files are at most 15 MiB; files served back to the page get `Content-Security-Policy: sandbox` and HTML/SVG/XML are sent as `application/octet-stream`.

## 5. Local layout

```
$VAULT_HOME (default ~/.local/share/vault, 0700)
  device.json            {"v":1,"device":"<16 hex>","created":…}
  keys/<group>/…         §2
  log/<device-hex>/…     §3
  sync.json              last seq pulled per device, last pushed seq, last sync/error
  remote.vcred           R2 token sealed with the daily GMK (never synced, never backed up)
  serve.token            web app token (never synced, never backed up)
  monitor.json           watched servers and websites: names, addresses, users (plain text)
  monitor-state.json     their last state and measurements (plain text)
  monitor_ed25519        SSH key for monitoring, limited on the server to one command
  claude-actions.json    the last messages sent to Claude Code (plain text)
  .lock                  flock; serialises writers (menu + terminal)
```

- Files are mode 0600 and written to a temp file, fsynced, then linked into place. An entry path that already exists is never overwritten.
- There is **no plaintext cache of items**: the plain files above belong to monitoring, which works while the vault is locked. Every command decrypts in memory (milliseconds for thousands of entries).
- `~/.config/vault/config.toml` holds per-device preferences, `@aliases` and place colours only, never secrets. It does contain the names of places.

## 6. Sync protocol

Hub: one dedicated R2 bucket, used through an API token **scoped to that bucket** (never account keys).

The token is stored in `$VAULT_HOME/remote.vcred`, sealed with the `daily` GMK (AD `vault/remote/v1`), per device and never synced. After an unlock it is also held in the key cache **with no expiry**, so timers keep syncing ciphertext while the vault is locked, until logout or reboot. After a reboot, sync resumes at the first unlock. `onism lock` does not drop it: it grants access only to ciphertext.

**Object keys**, which mirror the local layout:

```
v1/keys/<group>/group.json
v1/keys/<group>/ws-<id>.json
v1/keys/<group>/retired-<old id>.json
v1/log/<device-hex>/<seq>.ve
v1/files/<ws id>/<blob id>.vf
```

No titles, projects or timestamps appear in keys. A group's name does (`daily`, `high`). The bucket reveals the number of devices, the number of entries and files per device and workspace id, when they were written, and approximate sizes (256-byte steps for entries, 4 KB for files).

**Push** (immediately after every write, then on every sync):

1. For each local own entry with `seq > sync.pushed`: `PUT v1/log/<me>/<seq>.ve` with `If-None-Match: *`. A `412` response means something is already there. The same bytes count as success. Different bytes are judged with the workspace keys: if ours is genuine and the other isn't (forged with a leaked token), ours replaces it (`If-Match`), with a warning. Otherwise two devices share one id (a copied data folder), and the upload stops with an error.
2. Upload missing `ws-*.json` and `retired-*.json` files the same way. Upload `group.json` with `If-None-Match: *` the first time (later changes: see "group.json" below).
3. Record `sync.pushed`.
4. **Heal** (full sync only, i.e. the 5-minute timer and `onism sync`): list every device prefix and upload any local entry the bucket lacks, from any device, with `If-None-Match`. A wiped or partly deleted bucket refills itself from whichever device has the files, and a fresh bucket after `onism import` fills on the first sync. Where an entry is in both places and differs (its MD5 is the `ETag`), and only one of the two is genuine, that one replaces the other. This needs the keys, so a locked device changes nothing.

**group.json** changes only when a passphrase changes. When the bucket's copy differs from the local one:

- If the group is **unlocked** here, its `auth` tag is checked with the GMK. Genuine and newer → it replaces the local file. Genuine and older → ours is uploaded (`If-Match`). **Not genuine** (forged, e.g. with a leaked token) → a warning, and ours is uploaded over it.
- If the group is **locked** here, a newer copy is only parked as `group.pending.json`. A working key file is never replaced by one that has not been checked. At the next unlock: if the passphrase opens the current file, the pending one is taken if its tag verifies with that GMK and its `rev` is higher, otherwise deleted. If only the pending file opens (the passphrase was changed elsewhere), it is taken only if its GMK also unwraps an existing workspace key and its tag verifies. A forger cannot do that without the real GMK.

**Pull** (right before every read, if the last pull was more than about a minute ago, plus timers):

1. `ListObjectsV2 prefix=v1/log/ delimiter=/` returns the device prefixes.
2. For each device `d`: `ListObjectsV2 prefix=v1/log/<d>/ start-after=v1/log/<d>/<sync.seen[d] padded>`, then GET each new object. A GET writes nothing if the file exists, and a new file is written with the "never overwrite" rule.
3. `ListObjectsV2 prefix=v1/keys/` fetches unseen `ws-*.json` files and a newer `group.json`.
4. An entry with a known workspace id that fails authentication isn't stored, with a warning. While the vault is locked this can't be checked: then it is stored, never applied, and replaced later by the real one (see Heal).
5. Advance `sync.seen[d]` only past contiguous sequence numbers, so a gap is retried.

**Joining a device:** `onism init --join` pulls `v1/keys/`, creates a new random device id (ids are never reused or copied), and unlocks with the existing passphrase.

**Triggers:**
- Linux: push after each write, pull before each read, a systemd user timer every 5 minutes, and `onism sync` on demand.
- Android app: the same, with a system job about every 15 minutes. In Termux, the Termux:API job scheduler does this.

## 7. Session and auto-lock

- An unlocked GMK lives in the **kernel user keyring** as a `user` key named `vault:<hash(home)>:<group>`, with permissions `0x3f3f0000`: possessor and same uid only.
- The expiry is `lock_minutes` (default 15) and **slides**: every use pushes it back. `onism lock` invalidates it immediately.
- Trust boundary: any process of the same user can read the key while it is unlocked, the same as ssh-agent or an unlocked password manager.
- Android's seccomp policy kills apps that call `keyctl`, so the Android build never calls it. Instead it uses an in-memory **agent** (`vault _agent`, started on first unlock). Linux uses the same agent where the kernel's keyring can't be used, such as in some containers.
  - It listens on a 0600 unix socket in a 0700 directory under `$TMPDIR`, which is app-private in Termux.
  - It checks `SO_PEERCRED` (same uid only) and applies the same sliding timeout.
  - It exits after 30 minutes with nothing stored.
- `status`, `agenda` and the bar widget only **peek**, which never extends the timeout, so polling cannot keep the vault unlocked.

### Agenda (reminders while locked)

Whenever the vault is read while `daily` is unlocked, the upcoming reminders of the `daily` group (title, place, time; from 7 days ago to 30 days ahead, not done) are written to `$XDG_RUNTIME_DIR/vault-<hash>/agenda.json`. That is tmpfs on Linux, and the app's private storage on Android (`$TMPDIR`), mode 0600.

`onism agenda`, `onism today`, `onism notify` (a timer every minute) and the bar read only this file. That's the trade-off: reminder titles from `daily` sit in storage your own user can read, the same boundary as the unlocked key. Groups other than `daily` never go into it.

## 8. Threat model and decisions

| Threat | Mitigation |
|---|---|
| R2 bucket or token leak | Only ciphertext and random ids. Workspace names are encrypted. Passphrase strength matters because `group.json` (salt + wrapped GMK) allows offline guessing; use 6+ random words. Argon2id at 128 MiB makes each guess expensive. |
| Leaked token wipes or overwrites the bucket | Devices never overwrite (`If-None-Match`) and never delete local data because the bucket changed. Every device has a full copy, and each full sync re-uploads anything missing (§6 Heal). A forged `group.json` is never applied and is replaced by an unlocked device (§6). An **R2 bucket lock rule** on the prefix `v1/log/` ([how](SYNC-CLOUDFLARE-R2.md#optional-bucket-lock)) makes entries undeletable even with the token. `onism export` writes an encrypted backup for a USB stick. |
| Secrets in shell history or `/proc/*/cmdline` | Secrets are never accepted inline (`pass=…` is refused). vault prompts on `/dev/tty`, or uses `--gen` or `--secret-stdin`. Launcher text goes through stdin, not argv. |
| Clipboard history | Secrets are copied with `wl-copy --sensitive` (offers `x-kde-passwordManagerHint`), which clipboard history programs that know it skip. The clipboard auto-clears after 20 s, only if it still holds the same value (compared by a hash passed through a pipe, never argv). |
| Editor leaks | Edits happen in `/dev/shm/vault-<uid>/` (tmpfs, 0700/0600). vim/nvim run with no swap, undo, backup or shada. The file is zeroed and removed. |
| Core dumps (systemd-coredump is on) | `RLIMIT_CORE=0` and `PR_SET_DUMPABLE=0` at start. Dumpable=0 also blocks same-user ptrace. |
| Tampered or replayed files | AEAD with position-bound AD. Bad entries are skipped and reported, never applied. |
| Old secret versions | The log is append-only, so a changed password's old value persists (encrypted). `onism rekey <workspace>` copies the current state under a new key and destroys the old key everywhere (§4a). Backups made before then still hold it. |
| Lost passphrase | No recovery by design. Keep an offline copy. |
| Client contracts | Check whether storing client credentials is allowed. If not, store a pointer (where to find it), not the secret. |

## 9. Android and the web app

- The Android app is the same Go binary, built with `GOOS=android GOARCH=arm64`, inside a small Java shell ([android/README.md](../android/README.md)). The shell passes the time zone and the phone's DNS servers, because Go can't find them on Android.
- The same binary also runs in Termux, with the scripts in `integrations/termux`. There the time zone comes from `getprop persist.sys.timezone` and DNS from Termux's `resolv.conf`.
- `onism serve` (API in [SERVE_API.md](SERVE_API.md)) runs the web app on `127.0.0.1` only. It uses a persistent per-device bearer token, a Host-header check against DNS rebinding, and a strict CSP. Decryption stays in Go, and the page never sees keys or talks to the bucket.
- The CLI's `--json` output on `ls`, `find`, `show` and `due` is meant for other programs, such as the Omarchy bar widget.
