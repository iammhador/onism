# Problems and questions

## Problems

**The page says "Not connected" or "No access".**
This browser isn't signed in. In a terminal, run `onism serve --open`.

**The app doesn't open on Linux.**
See if it runs: `systemctl --user status vault-serve.service`. More in [Install on Linux](../INSTALL-LINUX.md#if-it-doesnt-work).

**"Wrong passphrase", but I'm sure it's right.**
Look for Caps Lock and the keyboard language. Spaces count. Did you change the passphrase on another device? Use the new one.

**Copying a password does nothing on Linux.**
Install `wl-clipboard` (Wayland) or `xclip` (X11). See [Optional helpers](../INSTALL-LINUX.md#optional-helpers).

**No notifications.**
On Linux, install the notification helper. On Android, allow notifications and set the battery to **Unrestricted**: [Good settings](../INSTALL-ANDROID.md#good-settings).

**Sync shows an error.**
The message says why. [The sync guide](../SYNC-CLOUDFLARE-R2.md#10-if-it-doesnt-work) explains each one.

**Something from my other device isn't here.**
Select the sync button on both devices, first on the one where you made the change. ONISM must be unlocked once after the computer starts.

**An item shows "Conflict".**
You changed it on two devices before they synced. Select **Compare and choose**.

**"This item changed since you opened it."**
A newer version arrived while you were typing. Copy your text, open the item again and paste it.

**Autofill shows nothing.** See [Autofill](autofill.md#it-shows-nothing).

**A server doesn't connect.** See [It doesn't connect](servers.md#it-doesnt-connect).

## Questions

**Is it free?**
Yes. ONISM is open source under the GPL, version 3. Sync uses your own storage at Cloudflare, which has a free amount. [What it costs](../SYNC-CLOUDFLARE-R2.md#what-it-costs).

**Can you read my data?**
No. There is no ONISM server, and nothing is sent to the people who make it.

**Can I use it on Windows, Mac or iPhone?**
No. Only Linux and Android.

**Can I share things with my family or team?**
No. ONISM is for one person. Use Bitwarden or 1Password for that.

**Does it need the internet?**
No. It needs it only for sync, servers, updates, the leak check and finding the date of a domain. [Everything ONISM connects to](../../SECURITY.md#what-onism-connects-to).

**Should I use it as my only password manager?**
It is a young project, and no outside expert has audited it. Keep a backup in another place, and keep the backup codes of your important accounts outside ONISM.

**What happens if the project stops?**
Your data is on your devices, and the app goes on working. The [format of the data](../SPEC.md) is written down, so another program can read it with your passphrase.

## Ask for help

Open an [issue on GitHub](https://github.com/iammhador/onism/issues). Write:

- your Linux distribution or your phone, and the Android version
- the ONISM version, from **Settings** → **App**
- what you did, what you expected, and what happened

**Never paste a password, a key, or a file from your ONISM folder.** Found a security problem? Don't open a public issue. Read [how to report it](../../SECURITY.md#report-a-problem).
