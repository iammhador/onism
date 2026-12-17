# What changed

The newest version is at the top.

## 3.0.0

The first public version.

- ONISM is open source, under the GNU GPL, version 3.
- **A demo in the browser:** [try ONISM](https://iammhador.github.io/onism/demo/) with made-up data, without installing it.
- **Documentation:** [a website](https://iammhador.github.io/onism/docs/) with one page for each topic, pictures and a search.
- **Linux:** one command installs it on any distribution with a 64-bit PC or ARM processor. Before, it was made for one desktop (Omarchy).
- **Android:** the app is a normal download for any phone with Android 10 or newer.
- **Updates** come from the releases on GitHub and are signed. You can turn off the check for updates.
- **Glyph lights** (Nothing phones) are no longer in the normal app, because Nothing's library isn't open. You can still [build the app with them](android/README.md#glyph-lights-nothing-phones-only).
- **A new device can start from a backup file**, also a phone. A backup of another ONISM is refused, with the reason.
- **Files on a server:** ONISM asks before it replaces a file that changed while you edited it, or one with the same name as your upload.
- Fixed: on some Linux systems ONISM stayed locked after the right passphrase, when it ran as a background service or in a container.
- Fixed: a reminder made in a terminal notifies, also when the app isn't open.
- Fixed: a time in quotes, such as `'!tomorrow 10:00'`, works in a terminal.
- Fixed: in the list of Claude's changes, the changes were pushed out of view, and the number of changed files was one too high.
- New guides: [Linux](docs/INSTALL-LINUX.md), [Android](docs/INSTALL-ANDROID.md), [sync with Cloudflare R2](docs/SYNC-CLOUDFLARE-R2.md).

## Before that

These versions were private.

- **2.7** (December 2026): a clearer app, and a layout for wide screens.
- **2.6**: a computer's sound together with its screen.
- **2.5**: another computer's screen inside the app.
- **2.4**: 24-hour graphs for servers, a morning summary, shutting down your own computers, updates from Settings.
- **2.1 to 2.3**: server overview, renewals, a new lock screen, icons, websites.
- **Before 2.1** (from November 2026, without numbers): the encrypted store and the commands, sync with Cloudflare R2, the web app, the Android app, autofill and 2FA codes, servers over SSH. The first name was `vault`. Some file names still use it.
