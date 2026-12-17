# Security

## Report a problem

**Please don't open a public issue for a security problem.** Report it privately:

1. Open <https://github.com/iammhador/onism>.
2. Select the **Security and quality** tab. On a small screen it can be in the `…` menu.
3. Select **Report a vulnerability**.
4. Fill in the form and select **Submit report**.

Write what can go wrong, the steps to show it, and your ONISM version. Use test data. **Never send your real passphrase, keys or files from your ONISM folder.**

ONISM is made in free time. There is no reward money and no promised answer time. You will be named in the release notes if you want that.

## Supported versions

Only the newest version gets security fixes. Please update before you report.

## What you should know first

- **Nobody independent has audited ONISM.** It uses known methods (Argon2id, XChaCha20-Poly1305) from Go's own crypto library and invents none. How they are put together has not been checked by outside experts.
- **A lost passphrase can't be recovered.** There is no reset and no back door. Keep it on paper.
- The exact format is in [docs/SPEC.md](docs/SPEC.md).

## What ONISM protects against

| What happens | What it means |
|---|---|
| Somebody copies your bucket, or Cloudflare looks inside | They see encrypted files, their sizes and times, and how many devices you have. Titles, names of places and contents are encrypted. They can try to guess your passphrase as often as they like, so it must be long. Use six random words. |
| Somebody has your bucket token | The same. They can also delete files or add bad ones. Your devices keep their own copy, refuse files that aren't genuine, and put the real ones back at the next sync while ONISM is unlocked. |
| Your device is stolen while it is off or ONISM is locked | Your notes, passwords and files are encrypted. [A few things aren't](#what-is-not-encrypted-on-your-device). |
| A changed or swapped file | It doesn't pass the check, and ONISM doesn't use it. |
| A page on the internet tries to talk to the app on your computer | The app listens only on `127.0.0.1`, needs a secret token, and checks the address it is called by. |
| Another user of the same computer (Linux) tries to open your app | ONISM refuses connections that don't come from your own user or from root. |
| A fake update | **Update now** in a downloaded ONISM checks a signature before it installs, so a changed file on GitHub is refused. Android checks that an update of the app has the same signature as the one you have. The [limits](#what-it-doesnt-protect-against) are below. |
| A server that pretends to be yours | ONISM remembers each server's identity and refuses to connect if it changes. |

## What it doesn't protect against

- **A bad program that runs as your user.** While ONISM is unlocked, it can reach your data. It can also read what you type, your screen and your clipboard.
- **An administrator (root)** of your computer, or a phone that is rooted or hacked.
- **A weak passphrase.**
- **Somebody at your unlocked device.** ONISM locks itself after 15 minutes without use. Lock it yourself when you leave.
- **Clipboard history programs** on X11. There is no way to tell them that a text is secret.
- **A changed first download.** `install.sh` compares the download with a checksum from the same place. That finds damage, not somebody who controls the GitHub page. It is the same when you run `install.sh` again to update, and when a copy built from source updates with `git pull`.
- **Another user who takes the port first.** If ONISM isn't running, another user of your computer can start a program on port 8787 that looks like it. `onism serve --open` notices that. A bookmark doesn't.
- **Old copies.** If somebody already copied your bucket or a backup, a new passphrase doesn't change that copy. Change the passwords that are in it.
- **A bug in ONISM.**

## What is not encrypted on your device

ONISM works while it is locked: it reminds you and watches your servers. For that, these are in files that only your own user can read:

- Titles, places and times of coming reminders and meetings. On Linux they are only in memory. On Android they are in the app's private storage.
- If you watch servers or websites: their names, addresses and user names, and the last measurements.
- If you turn on monitoring with a key: a separate SSH key that can only run the command for the measurements.
- If you send messages to Claude Code from ONISM: the last ones you sent.
- The names of your places in `config.toml`, if you use short names or colours.
- The token of the app on this device.

Encrypt the disk of your computer too. Phones do that by themselves.

## What ONISM connects to

It sends no statistics. It connects only to:

- **Your own bucket**, if you set up sync.
- **Your own servers and the websites you watch**, if you add them.
- **GitHub**, to ask for a new version. Turn it off in Settings → App.
- **Have I Been Pwned**, only when you ask for a check for leaked passwords. It gets the first 5 characters of a hash of each password, never the password.
- **rdap.org**, a public service for domain data, when you ask for a domain's end date or watch a website.
- **Cloudflare's DNS server (1.1.1.1)**, on Android, only when the phone doesn't tell ONISM which DNS server to use.
