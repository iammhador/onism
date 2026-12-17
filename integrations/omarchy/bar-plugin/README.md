# ONISM Pulse

An Omarchy shell bar widget for `vault`. It shows whether the vault is open
and which reminders are due soon. Plugin id: `io.github.iammhador.vault-pulse`.

## What it shows

- **Lock**: dim when locked, full brightness when unlocked (the `daily`
  group, or the first group if there is no `daily`). Very dim with a small
  `!` when the vault isn't set up, or when `vault` is missing.
- **Count**: the number of reminders and meetings in the next 24 hours,
  overdue reminders included (meetings are never overdue). It is hidden at 0 and turns red when any reminder is overdue.
- **Hover card**: the next reminders (when, title, `@where`), with a note
  saying how old the list is while the vault is locked. It also shows the
  lock state of each group and the last sync time or sync error. Buttons:
  **Search**, **Add**, **Log**, **App** (opens the web app), **Sync** and
  **Lock/Unlock**, or **Set up**
  when the vault isn't initialized.

## Clicks

| Click  | Does |
|--------|------|
| Left   | `~/.local/bin/vault-menu`, or `vault-unlock` (which runs `vault init`) when the vault isn't set up |
| Right  | `vault lock` when unlocked, otherwise `~/.local/bin/vault-unlock` |
| Middle | `vault sync`, then refresh |

Scripts start through `uwsm-app --`, so the bar never waits on them. If
`vault-unlock` is missing, the widget opens a floating terminal that runs
`vault unlock` or `vault init` instead.

## Data

The widget polls every 20 s, and every 3 s for 90 s after a click. It only
ever runs `vault status --json` and `vault agenda --json`. Neither command
prompts or extends the auto-lock timer, so the bar never keeps the vault
unlocked. A non-zero exit or invalid JSON counts as "not set up". `vault` is
looked up in `~/.local/bin` first, then on `PATH`.

From the command line:

```bash
omarchy-shell vault-pulse refresh   # re-read now (e.g. from vault after unlock/lock)
omarchy-shell vault-pulse sync
omarchy-shell vault-pulse lock
```

## Install

```bash
cp -r integrations/omarchy/bar-plugin ~/.config/omarchy/plugins/io.github.iammhador.vault-pulse
omarchy plugin validate ~/.config/omarchy/plugins/io.github.iammhador.vault-pulse
omarchy plugin enable io.github.iammhador.vault-pulse --section right --after io.github.iammhador.notification-pulse
```

Copy the folder; don't symlink it, because the validator rejects symlinks.
After updating an installed copy, run `omarchy restart shell`. The shell's
hot reload can keep serving the old compiled widget.

Settings (`omarchy bar set io.github.iammhador.vault-pulse <key> <value>`):
`pollSeconds` (10-300, default 20), `showCount` (default true), and
`upcoming` (rows in the card, 1-10, default 5).

Tests: `node tests/model.test.js`.
