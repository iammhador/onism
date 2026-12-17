# Install ONISM on Linux

ONISM is one program. It runs on your computer and shows the app in your browser. It needs no account and no root password.

**Contents:** [What you need](#what-you-need) · [Install](#install) · [First start](#first-start) · [Optional helpers](#optional-helpers) · [Options](#options) · [By hand](#install-by-hand) · [From source](#build-from-source) · [Updating](#updating) · [Uninstall](#uninstall) · [If it doesn't work](#if-it-doesnt-work)

## What you need

- A 64-bit Linux computer. To see its type, run `uname -m`. `x86_64` is a normal PC. `aarch64` is 64-bit ARM.
- A current browser, such as Firefox or Chrome.
- `curl`. Most systems have it.
- For the background services: systemd. Ubuntu, Debian, Fedora, Arch and openSUSE have it. Without systemd, see [Options](#options).

## Install

1. Open a terminal.
2. Run this command as your normal user, **without** `sudo`:

   ```
   curl -fsSL https://github.com/iammhador/onism/releases/latest/download/install.sh | sh
   ```

It downloads ONISM, checks that the file is complete and unchanged, and puts the program in `~/.local/bin`. It also turns on small background services for your user: the app, sync, reminders, a daily backup, and server monitoring.

**You should see** `Installed onism 3.0.0 in …/.local/bin` (or a newer number). If it adds a note about your `PATH`, do what the note says.

**Want to read the script first?** That is a good habit.

```
curl -fsSL https://github.com/iammhador/onism/releases/latest/download/install.sh -o install.sh
less install.sh
sh install.sh
```

Press `q` to leave `less`.

## First start

1. Run:

   ```
   onism serve --open
   ```

   **You should see** ONISM in your browser, at <http://127.0.0.1:8787>. `127.0.0.1` means "this computer". Other people on your network can't open it.

2. Choose one:
   - **Start fresh**: ONISM is new for you. The page shows six random words that make a good passphrase. Use them, or your own (at least 12 characters). Type it twice, write it down, tick **I wrote it down**, and select **Create**.
   - **I already use ONISM on another device**: for when you use sync. See [Add a second device](SYNC-CLOUDFLARE-R2.md#8-add-a-second-device).
   - **I have a backup file**: for a new device without sync. See [On a new device](manual/backups.md#on-a-new-device).

3. **Keep the paper with the passphrase in a safe place.** Nobody can reset it. Without it, your data is lost.

4. Bookmark the page. This browser is now signed in to the app. For another browser, copy the address from `onism serve --print-url`. That address is a key: don't send it to anyone.

Do you prefer the terminal? `onism init` does the same as step 2.

Next: [sync with your phone](SYNC-CLOUDFLARE-R2.md), or see [your first ten minutes](manual/first-steps.md).

## Optional helpers

ONISM works without these. Each one adds one thing.

| For | Arch, Omarchy | Debian, Ubuntu | Fedora | openSUSE |
|---|---|---|---|---|
| Copying passwords, on Wayland | `wl-clipboard` | `wl-clipboard` | `wl-clipboard` | `wl-clipboard` |
| Copying passwords, on X11 | `xclip` | `xclip` | `xclip` | `xclip` |
| Reminder notifications | `libnotify` | `libnotify-bin` | `libnotify` | `libnotify-tools` |
| `onism ssh` in your own terminal | `openssh` | `openssh-client` | `openssh-clients` | `openssh-clients` |
| `onism fill` (types a login for you) | `wtype` | `wtype` | `wtype` | `wtype` |

Wayland or X11? Run `echo $XDG_SESSION_TYPE`.

For example, on Ubuntu with Wayland:

```
sudo apt install wl-clipboard libnotify-bin
```

`onism fill` works on Wayland desktops that let programs type, such as Hyprland and Sway. It doesn't work on GNOME.

To see or hear **another** computer (the Screen page), that other computer needs something too. ONISM tells you what is missing and shows the command. Sound needs `parec` there, and `ffmpeg` makes the sound use less data.

## Options

Add options after `sh -s --`:

```
curl -fsSL https://github.com/iammhador/onism/releases/latest/download/install.sh | sh -s -- --no-service
```

| Option | What it does |
|---|---|
| `--no-service` | Installs only the program. You start it yourself. |
| `--omarchy` | Adds the menu scripts for the [Omarchy](GUIDE.md#omarchy) desktop. |
| `--version v3.0.0` | Installs that version, not the newest. |
| `--uninstall` | Removes ONISM. Your data stays. |

**Without systemd**, use `--no-service` and start the app yourself:

```
onism serve --open --detach
```

Then nothing runs by itself. For sync, reminders and backups, run these from cron or another scheduler:

```
onism sync --quiet               every 5 minutes
onism notify                     every minute
onism backup --auto --quiet      once a day
onism monitor --once             every 2 minutes, only if you watch servers
```

## Install by hand

Use this if you don't want to run a script.

1. Choose the file for your computer: `amd64` for `x86_64`, `arm64` for `aarch64`.
2. Download it, and the list of checksums:

   ```
   mkdir onism-download
   cd onism-download
   curl -fLO https://github.com/iammhador/onism/releases/latest/download/onism-linux-amd64.tar.gz
   curl -fLO https://github.com/iammhador/onism/releases/latest/download/SHA256SUMS
   ```

3. Check the download:

   ```
   sha256sum --ignore-missing -c SHA256SUMS
   ```

   **You should see** `onism-linux-amd64.tar.gz: OK`. If it says `FAILED`, delete the file and download it again. Don't use it.

4. Unpack and install:

   ```
   tar xzf onism-linux-amd64.tar.gz
   install -Dm755 onism/onism ~/.local/bin/onism
   ```

5. Check that it runs:

   ```
   ~/.local/bin/onism version
   ```

6. Start it: `onism serve --open`.

The checksum tells you that the download isn't damaged. It can't tell you who made it, because both files come from the same place. The install script does the same check. The list is also signed (`SHA256SUMS.sig`). When ONISM updates itself, it checks that signature first.

**Background services.** If you want them:

```
mkdir -p ~/.config/systemd/user
cp onism/systemd/* ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now vault-serve.service vault-sync.timer vault-notify.timer vault-backup.timer vault-monitor.timer
```

The services are called `vault-…` because that was the first name of the project.

## Build from source

You need `git`, `make` and **Go 1.27.3 or newer**. Your distribution's Go may be older. Then get it from <https://go.dev/dl/>.

```
git clone https://github.com/iammhador/onism.git
cd onism
make test
make install
make install-systemd
```

- `make test` is optional.
- `make install` puts the program and the Omarchy scripts in `~/.local/bin`. On other desktops the scripts do nothing.
- `make install-systemd` turns on the background services. Skip it if you don't want them.

Keep the folder. A copy that you built yourself updates from it.

## Updating

In the app: **Settings** → **App** → **Update now**.

ONISM downloads the new version, checks its signature, makes a backup, installs, and starts again. If a step fails, the version you have stays. The version before it is kept next to the program as `onism.old`.

- If ONISM isn't run by the background service, stop it and start it again yourself after the update. The page tells you.
- You can also run the install command again. It checks that the download is complete, but not the signature. **Update now** checks both.
- Built from source? **Update now** gets the new code with git, runs the tests and installs. Or do it yourself: `git pull && make install`.

ONISM looks for a new version every few hours. It asks GitHub for the newest version number and sends nothing about you. GitHub sees your internet address, as with any website. To stop this, turn off **Check for updates** in **Settings** → **App**.

## Uninstall

```
curl -fsSL https://github.com/iammhador/onism/releases/latest/download/install.sh | sh -s -- --uninstall
```

This removes the program and the services. **Your data stays**:

- `~/.local/share/vault`: your notes and passwords, encrypted
- `~/.local/share/vault-backups`: the daily backups
- `~/.config/vault`: your settings

To delete the data too, first be sure that you have it on another device or in a backup somewhere else. Then delete those three folders. This can't be undone.

## If it doesn't work

**`onism: command not found`**
`~/.local/bin` isn't in your PATH. Log out and in again. If that doesn't help, add this line to `~/.bashrc` (or `~/.zshrc`) and open a new terminal:

```
export PATH="$HOME/.local/bin:$PATH"
```

**The page says "Not connected" or "No access"**
This browser isn't signed in yet. Run `onism serve --open`.

**The browser can't open the page**
See if the app runs:

```
systemctl --user status vault-serve.service
journalctl --user -u vault-serve.service -n 30
```

**`address already in use`**
Another program uses port 8787. Put `serve_port = 8788` in `~/.config/vault/config.toml`, above any line with `[ ]`. The background service has its port in its own file: run `systemctl --user edit --full vault-serve.service` and change `8787` there too.

**Copying a password does nothing**
Install the [clipboard helper](#optional-helpers) for your desktop.

**No reminder notifications**
Install the notification helper. Then check the timer with `systemctl --user list-timers`. You should see `vault-notify.timer`.

**Services stop when you log out**
That is how user services work. They start again when you log in. On a computer that is always on, `loginctl enable-linger` keeps them running.

**Something else**
Open an [issue](https://github.com/iammhador/onism/issues). Write your distribution, the output of `onism version`, and the message. Never paste a password, a key or a file from your ONISM folder.
