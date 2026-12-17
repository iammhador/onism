# ONISM for Android

A real app (`onism.apk`) for any phone with **Android 10 or newer and a 64-bit
ARM processor** (arm64-v8a, which is nearly every phone sold in recent years).
It needs no Termux and no other app.

## Install it

1. Get `onism.apk` from the project's Releases page on the phone, or build it
   yourself (below) and send it to the phone.
2. Open the file. When Android asks, allow "Install unknown apps" for the
   browser or file manager you opened it with.
3. Open ONISM and start a new vault, or join the one you already have with your
   R2 details and passphrase.

Later versions install over the app and your data stays, as long as they come
from the same place: see [Your own key](#your-own-key).

Some phone makers stop apps in the background to save battery. If reminders
arrive late or not at all, set ONISM's battery use to "Unrestricted" in the
phone's settings (the wording differs per maker).

## Build it yourself

You need, on Linux:

- **Go**, the version in `go.mod` or newer: <https://go.dev/dl/>
- **A JDK**, 17 or newer (not only a JRE), and `zip`: from your package manager
- **The Android SDK**. Android Studio installs one; without it:
  1. Download "Command line tools only" from
     <https://developer.android.com/studio#command-line-tools-only>.
  2. Unpack it so that this file exists:
     `~/Android/Sdk/cmdline-tools/latest/bin/sdkmanager`
  3. Install the two parts the build uses (it asks you to accept Google's
     licence):

     ```bash
     ~/Android/Sdk/cmdline-tools/latest/bin/sdkmanager "platforms;android-36" "build-tools;37.0.0"
     ```

Then, in the project folder:

```bash
make apk        # writes dist/onism.apk
```

If something is missing, the build says what it is and how to get it. Settings
you can give it, as in `ANDROID_HOME=/opt/android-sdk make apk`:

| Setting | Does |
|---|---|
| `ANDROID_HOME` | Where the Android SDK is (default `~/Android/Sdk`) |
| `BUILD_TOOLS`, `PLATFORM` | Other SDK versions than `37.0.0` and `android-36` |
| `GLYPH_JAR` | Adds the lights of Nothing phones: see [Glyph lights](#glyph-lights-nothing-phones-only) |
| `DEBUG=1` | A debuggable build, for testing only: `dist/onism-debug.apk` |
| `ABI=x86_64` | A build for the emulator: `dist/onism-x86_64.apk`. Also needs an Android NDK |

There is no Gradle: `build.sh` uses Go, javac and the SDK's own tools (aapt2,
d8, zipalign, apksigner).

### Your own key

Android installs an update over an app only when both are signed with the same
key. The first build makes one for you in `~/.local/share/vault-android/`
(`release.jks` and its password in `pass`). It is not in the repo.

- **Keep that folder, and a copy of it somewhere safe.** Without it you can't
  update the app you built.
- **A build of your own can't update the app from the official release**, nor
  the other way round: the keys differ, and Android refuses to install it. To
  change from one to the other you have to uninstall the app first, and that
  **deletes the vault on the phone**. Before you do, check that sync works (then
  join again with your R2 details and passphrase) or download a backup.

## Glyph lights (Nothing phones only)

On a Nothing phone with Android 14 or newer, ONISM can blink the lights on the
back for a reminder, and use them as a countdown to a meeting. This needs a
library from Nothing that has no open licence, so it is not in this repo and a
normal build leaves the feature out: no "Glyph lights" in Settings, and none of
Nothing's code in the app.

To build with it, get the library from Nothing:

1. Open <https://github.com/Nothing-Developer-Programme/Glyph-Developer-Kit> and
   download the `.aar` file in its `sdk` folder (`glyph-matrix-sdk-2.0.aar` when
   this was written).
2. Take `classes.jar` out of it (an `.aar` is a zip file) and build:

   ```bash
   unzip glyph-matrix-sdk-2.0.aar classes.jar -d ~/glyph
   GLYPH_JAR=~/glyph/classes.jar make apk
   ```

3. Install it and look for Settings → **Glyph lights**. If **Test lights** does
   nothing, turn on the phone's Glyph debug mode once, from a computer:
   `adb shell settings put global nt_glyph_interface_debug_enable 1`

Keep that APK for yourself: it contains Nothing's code, which you may not be
allowed to pass on.

In the source, `glyph/with-kit` is the real code and `glyph/without-kit` a class
with the same methods that do nothing. `build.sh` compiles one of them, and adds
Nothing's permission and key to the manifest only for the first.

## How it works

The app is a small Java shell around two things this repo already has:

- **The engine**: the same Go program as on a computer, built for
  android/arm64 and shipped as `lib/arm64-v8a/libvault.so`, so Android unpacks
  it with execute permission. It runs `onism serve` on 127.0.0.1 inside the
  app. Encryption, sync and every screen live there.
- **The screens**: the web app from `internal/serve/web`, shown in a WebView.

The Java side only adds what a phone app needs:

| Piece | Does |
|---|---|
| `AppActivity` | Starts the engine, shows the screens, opens links in the browser, app shortcuts (long-press the icon: Add, SSH, Renewals, Days, All). The launcher entries are `<activity-alias>`es of it (`.MainActivity` is the usual icon, `.IconOwl` and so on the others), one enabled at a time: Settings → App icon. `android/tools/make-icons.py` draws them all |
| `NativeBridge` | `window.VaultNative.copy`: puts values on the clipboard, marked sensitive for secrets, cleared after 20 s. `appIcon` / `setAppIcon` switch the launcher icon, `pinIcon` adds a home screen icon with your own picture |
| `Reminders` / `ReminderReceiver` | Exact alarms 10 min before and at the time of each reminder and meeting, and the notice some days before a renewal (`ahead`), from `onism agenda` (works while locked); re-checks before notifying |
| `SyncJob` | About every 15 min: `onism sync`, then refresh the alarms |
| `BootReceiver` | Puts the job and alarms back after a reboot or update |
| `FillService` | Android autofill service: finds the username, password and 2FA-code boxes (`FillFields`), asks the engine which logins fit the website or app (`/api/autofill`), and offers them as keyboard chips (`InlineChip`, the androidx v1 slice format) and dropdown rows. No suggestion carries a value |
| `SaveActivity` | Opens from Android's "Save to ONISM?" prompt: saves a new login or updates a saved one's password (`/api/autofill/save`). The typed values wait in memory behind a random token, never in the intent |
| `SheetActivity` | The shared small ONISM sheet for both: frame, styled views, fingerprint or passphrase unlock |
| `FillActivity` | Opens when a suggestion is tapped: unlocks (fingerprint or passphrase), lets you pick or search, confirms before filling a login into a site it isn't saved for, then returns the values (`/api/autofill/values`) |

The app runs the engine with `VAULT_APP=1`, its data in the app's private
storage, the phone's DNS servers in `VAULT_DNS` and its time zone in `TZ`.
First-run setup (join from R2, or a new vault) and sync setup are screens in
the app (`/api/setup/*`, `/api/remote`).

### Servers (SSH tab)

- `TermWebView`: the app's WebView. While a terminal has the focus the page
  picks the keyboard with `VaultNative.termMode(n)`: 2 (the default) is the
  normal keyboard with suggestions and swipe typing but no autocorrect or
  capitals; 1 is plain keys (visible-password, no suggestions), as Termux
  does; 0 is a normal page again. Both ask the keyboard not to learn what is
  typed. In mode 2 the page takes the typing in an unseen text box and sends
  each change to the server as backspaces plus the new text.
- `SessionService`: a foreground service (`specialUse`) while terminals or
  port forwards are open, so Android keeps the app and the engine holding
  the SSH connections; **Disconnect** on its notification closes them. With
  "Claude live" on it also checks the Claude computers every minute.
- `ServerAlerts` / `ClaudeReceiver`: server, website and Claude notifications
  (from `SyncJob` running `onism monitor --once --json` about every 15
  minutes). Claude's have **Reply** (inline) and **Allow/Deny**, sent to
  Claude's tmux pane through `/api/x/claude/send`.
- `VaultNative.openExternal(url)` opens a port forward's page in Chrome, or in
  the usual browser when Chrome isn't installed (the WebView never loads other
  local ports).
- `VaultNative.screenView(on, sideways)`: while a computer's screen is open
  (screen.js) the phone stays awake, its system bars hide, and it turns
  sideways if asked.
