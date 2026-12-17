# Commands

Most things in the app also work in a Linux terminal. `onism help` shows the short list.

**An item** is its short id, such as `cesajc`, or words from its title. If more than one fits, ONISM asks.

**A place** starts with `@`: `@work`, `@work/webshop`, or only `@webshop`.

**A tag** starts with `+`.

## Add

| Command | What it does |
|---|---|
| `onism note @webshop fix the logo` | A note |
| `onism note @webshop` | A long note, in your editor |
| `onism remind tomorrow 10:00 send invoice` | A reminder |
| `onism meeting @work mon 11:00 review with=Sam` | A meeting |
| `onism add @work login GitHub user=sam` | A login. ONISM asks for the password. |
| `onism add @work server web1 host=203.0.113.10 user=deploy` | A server |
| `onism add @work env API_KEY` | A secret key. ONISM asks for the value. |
| `onism log @webshop fixed the checkout` | A line in today's work log |
| `onism append logo one more line` | A line at the end of an item |

A password is never part of a command, because other programs can see commands. ONISM asks for it, or makes one when you press Enter.

## Times

`today 18:00` · `tomorrow 3pm` · `mon 10:00` · `25/12 09:30` · `2026-12-25 09:30` · `+2h` · `+30m` · `+3d`

`25/12` is day and month. `mon` is the next Monday. In bash, put quotes around a time that starts with `!`.

## Find and read

| Command | What it does |
|---|---|
| `onism find logo` | Searches |
| `onism ls @webshop` | Lists a place |
| `onism show logo` | Shows an item. Passwords are hidden. |
| `onism get github` | Copies the password |
| `onism get github user` | Copies another field |
| `onism otp github` | Copies the 2FA code |
| `onism today` | What is due. Works while locked. |
| `onism week` | The next seven days |
| `onism places`, `onism tags` | Your places and tags |

## Change

| Command | What it does |
|---|---|
| `onism edit logo` | Opens it in your editor |
| `onism done invoice` | Finishes a reminder |
| `onism pin logo`, `onism unpin logo` | Keeps it at the top, or not |
| `onism archive @webshop` | Hides a finished project. `unarchive` brings it back. |
| `onism rm logo` | Deletes it. Bring it back in the app: **Settings** → **Trash**. |
| `onism resolve logo` | Chooses a version after a conflict |

## Passwords and servers

| Command | What it does |
|---|---|
| `onism fill github --delay 5s` | Waits 5 seconds, then types the username and password in the window you are in. [Read this first](autofill.md#on-linux). |
| `onism breach` | Checks your passwords against known leaks |
| `onism ssh web1` | Opens SSH in this terminal |
| `onism monitor --once` | Checks servers and websites now |

## Lock, sync, backup

| Command | What it does |
|---|---|
| `onism serve --open` | Opens the app in your browser |
| `onism unlock`, `onism lock` | Opens and closes |
| `onism status` | What is open, and the last sync |
| `onism passwd` | Changes the passphrase |
| `onism sync` | Syncs now |
| `onism remote set` | Connects to your bucket |
| `onism init --join` | Sets up this device from your bucket |
| `onism export FOLDER` | Makes a backup |
| `onism import FILE` | Adds what this device is missing from a backup |

## Workspaces

| Command | What it does |
|---|---|
| `onism ws` | Lists them |
| `onism ws add studio` | Makes one |
| `onism ws add secure --group high` | Makes one with its own passphrase |
| `onism rekey work` | A new key for a workspace. Old versions of its passwords can't be read any more. |

## In scripts

Add `--json` to a reading command to get data that a program can read. Don't put passwords in scripts. `onism get NAME --print` prints one when the script runs, if ONISM is unlocked.
