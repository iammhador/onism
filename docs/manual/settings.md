# Settings

Open **Settings** with the sliders at the top right.

| Part | What is in it |
|---|---|
| **Sync** | The connection to your bucket, and **Sync now** |
| **Tools** | Trash, backups, password health, calendar, import |
| **Appearance** | Light, dark or automatic, and the main colour |
| **App** | The version, updates, licences |
| **Advanced** | Places, your own computers, and settings of this device |

On a phone there are also the app icon, the home screen widget, autofill and the fingerprint.

## Updates

**Settings** → **App** shows if there is a new version. On Linux, **Update now** installs it. On Android, you download the new file and install it over the old one. Your data stays.

ONISM asks GitHub for the newest version every few hours. It sends nothing about you. Turn this off with **Check for updates**.

## Fingerprint (phone)

**Settings** → **Fingerprint** → **Turn on**. Type your passphrase once and touch the sensor.

After you add a new fingerprint to the phone, or change the passphrase, the fingerprint is switched off. Unlock with your passphrase and turn it on again here. Keep the passphrase on paper: the fingerprint doesn't replace it.

## Change the passphrase

In a Linux terminal: `onism passwd`. Your other devices ask for the new one after they sync. A device that was locked at that time may take the old one once more.

Old backups still open with the old passphrase.

**Does somebody know the old passphrase and have a copy of your data,** such as a lost device or a backup? Then a new passphrase isn't enough. Follow [You lost a device](backups.md#you-lost-a-device).

## The settings file (Linux)

`~/.config/vault/config.toml` has the choices for one computer. There are never secrets in it. You don't need to touch it: the app writes most of it.

| Setting | Normally | What it does |
|---|---|---|
| `default` | `"personal"` | The place for new things when you choose none |
| `editor` | your system's editor | The program for `onism edit` |
| `clip_clear_seconds` | `20` | How long a copied password stays in the clipboard |
| `lock_minutes` | `15` | Minutes without use until ONISM locks |
| `remind_before_minutes` | `10` | The early notice for a reminder. `-1` turns it off. |
| `serve_port` | `8787` | The port for `onism serve` in a terminal. The background service has [its own setting](../INSTALL-LINUX.md#if-it-doesnt-work). |
| `check_updates` | `true` | Look for new versions |

Short names for places go at the end of the file:

```
[alias]
ms = "work/mobileapp"
```

Then `@ms` means `@work/mobileapp`. After a change, restart the app: `systemctl --user restart vault-serve.service`.

## Where your data is (Linux)

| Folder | What |
|---|---|
| `~/.local/share/vault` | Your data, encrypted |
| `~/.local/share/vault-backups` | The daily backups |
| `~/.config/vault` | Your settings |

The folders are called `vault` because that was the first name of ONISM.
