# Backups and lost devices

## What ONISM does by itself

Once a day it makes an encrypted backup and keeps the newest 14 (5 on a phone) **on the same device**. On Linux this needs the background services, which the installer turns on. A backup on the same device doesn't help when the device is stolen or broken.

So do one of these too:

- **[Sync](../SYNC-CLOUDFLARE-R2.md)** to a second device. Then each device has everything.
- **Copy a backup** to a USB stick or another computer, once a month for example.

## Make a backup now

**In the app:** **Settings** → **Backups** → **Back up now**. Then save the file somewhere else.

**In a Linux terminal:** `onism export /path/to/usb-stick`. Check first that the stick is connected. If not, the backup lands on your computer's own disk.

A backup is encrypted. You need your passphrase to open it. Without the passphrase, nobody can open it, also not you.

## Bring a backup back

**In the app:** **Settings** → **Backups** → **Restore**, or **Restore from a file…**.

**In a Linux terminal:** `onism import backup.tar.gz`

Restoring adds what this device is missing. It doesn't undo anything: something that you deleted stays deleted, and a changed note keeps its newest text. For deleted things, see [below](#you-deleted-something).

### On a new device

1. Install ONISM and open it.
2. On the first screen, select **I have a backup file** and choose the file. **Don't select Start fresh**: that makes a new, empty ONISM, and it can't read your backup.
3. Unlock with the passphrase that you had when the backup was made.

In a Linux terminal: `onism import backup.tar.gz`, then `onism unlock`.

### An older version of something

Open the backup in a separate empty folder, so that your real data isn't touched:

```
export VAULT_HOME=~/old-onism VAULT_CONFIG=~/old-onism.toml
onism import backup.tar.gz
onism show "name of the note"
```

Close that terminal afterwards.

> **Test it once.** A backup that you never tried is only a hope.

## You deleted something

**Settings** → **Trash** → **Restore**. Deleted items stay there for 30 days. A deleted **workspace** isn't in the Trash: it is gone.

## You lost a device

Nobody can read your data on a lost or stolen phone or computer without your passphrase, if ONISM was locked. Still, do this today:

1. **Stop its access to your bucket.** [Make a new token at Cloudflare and delete the old one](../SYNC-CLOUDFLARE-R2.md#if-your-token-leaks). This is the step that keeps everything new away from the lost device. Put the new token in your other devices before you go on.
2. **Make old versions unreadable.** On another device, in a Linux terminal: `onism rekey personal`, then `onism rekey work`, and the same for each other workspace. This destroys old versions of your passwords on your other devices and in the bucket. It doesn't replace step 1.
3. **Change your most important passwords:** email first, then the bank.
4. **Was it open when you lost it, or may somebody know the passphrase?** Then treat every password in it as known, and change them all. To be fully safe, also start a new ONISM with a new passphrase and a new bucket. A new passphrase alone doesn't lock out somebody who has the old one and a copy of your data.

## You forgot your passphrase

There is no way back in. That is how ONISM keeps others out too. If a device is still unlocked, or opens with your fingerprint, act now: copy what you need by hand, and start again with a new passphrase.

## Bring your data in from another app

**Settings** → **Import**.

| From | File |
|---|---|
| Bitwarden | The export as `.json`, **not** encrypted |
| Google Keep | The `.zip` from takeout.google.com. Choose only Keep there. |
| Text files | `.txt` or `.md`, one by one or in a `.zip` |

1. Choose where the file is from, and the place it goes to.
2. Select **Choose file and import**.
3. **Check that everything came over.** From Bitwarden, these don't: passkeys, attached files, and the history of old passwords. ONISM doesn't list what it left out. Keep Bitwarden until you have moved those yourself.
4. **Delete the export file,** above all the one from Bitwarden. Everybody who finds it can read your passwords.

Importing the same file twice adds nothing.
