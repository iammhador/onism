# ONISM

Notes, passwords, reminders, calendar and your servers, in one encrypted app for Linux and Android.

**[iammhador.github.io/onism](https://iammhador.github.io/onism/)** shows what it does, with pictures.

Your data is on your own devices, encrypted with your passphrase. There is no ONISM account and no ONISM server. To use it on several devices, you connect a storage bucket of your own at Cloudflare. Only encrypted data goes there.

**[Try it in your browser](https://iammhador.github.io/onism/demo/)**: the real app with made-up data. Nothing to install, no account. What you type stays in that tab and is gone when you close it.

**[Read the documentation](https://iammhador.github.io/onism/docs/)**: how to install and use it, step by step, with pictures.

| | |
|---|---|
| ![The Today page: late and coming reminders, next meetings, recent items](docs/images/today.png) | ![An open login: the password shown as dots, with Copy and Reveal](docs/images/item.png) |
| ![The server list with processor, memory and disk for each server](docs/images/servers.png) | ![A terminal on a server, inside the app](docs/images/terminal.png) |
| ![Another computer's screen, shown in the app](docs/images/screen.png) | ![The calendar: a month, and one day's meetings and reminders](docs/images/calendar.png) |

<img src="docs/images/phone.png" alt="ONISM on an Android phone" width="280">

## Install

**Linux** (64-bit PC or ARM), as your normal user:

```
curl -fsSL https://github.com/iammhador/onism/releases/latest/download/install.sh | sh
onism serve --open
```

Want to read the script first, or install by hand? See [Install on Linux](docs/INSTALL-LINUX.md).

**Android** 10 or newer: download [onism.apk](https://github.com/iammhador/onism/releases/latest/download/onism.apk) on the phone and open it. Step by step: [Install on Android](docs/INSTALL-ANDROID.md).

**Write your passphrase on paper.** Nobody can reset it, also not the people who make ONISM.

## What it does

- **Notes** with tags, photos and files. A work log with one line per thing you did.
- **Passwords**: a generator, 2FA codes, autofill on Android, and a check for weak, reused and leaked passwords.
- **Reminders and meetings**, with notifications that also work while ONISM is locked. A calendar with an .ics link.
- **Renewals**: subscriptions, bills and domains, with what they cost a month.
- **Servers over SSH**: a terminal, files, commands you save, port forwards, processor and memory graphs, alerts, Docker, websites and certificates.
- **Another computer's screen**, with sound, over SSH.
- **Claude Code**: see and answer your sessions on your own computers, if you use it.
- **Import** from Bitwarden, Google Keep and text files. Encrypted backups.
- **A command for everything**: `onism note @work fix the logo`.

## Is it for you?

**Yes, if** you use Linux and maybe an Android phone, work alone, want these things in one place, and are happy to look after your own storage and backups.

**No, if** you need one of these:

- **iPhone, Windows or Mac.** There is no version for them.
- **Sharing with a team or family.** ONISM is for one person. Bitwarden and 1Password do sharing well.
- **Autofill in a desktop browser.** ONISM has no browser extension. KeePassXC and Bitwarden have one.
- **A way back in after you forget the passphrase.** There is none.
- **A product that experts have audited.** ONISM has not been audited. It is a young project.

## Security in short

- Encrypted with XChaCha20-Poly1305. The key comes from your passphrase through Argon2id.
- Without sync, your data stays on the device. With sync, Cloudflare stores encrypted files. It can see how many there are, how big and when, but not what is in them.
- The app on Linux listens only on your own computer.
- ONISM sends no statistics. It asks GitHub for new versions. You can turn that off.
- It can't protect you from a bad program that runs as you while ONISM is unlocked.

More in [SECURITY.md](SECURITY.md). Please report security problems there, not in a public issue.

## Guides

- **[The documentation](https://iammhador.github.io/onism/docs/)**: one page for each topic, with pictures and a search
- [Install on Linux](docs/INSTALL-LINUX.md)
- [Install on Android](docs/INSTALL-ANDROID.md)
- [Sync your devices with Cloudflare R2](docs/SYNC-CLOUDFLARE-R2.md): account, bucket, token, costs
- [Everything on one page](docs/GUIDE.md), also behind the **?** button in the app, with all [commands](docs/GUIDE.md#terminal)
- [How the data is stored and encrypted](docs/SPEC.md)
- [What changed](CHANGELOG.md)

## Build it

With Go 1.27.3 or newer, `git` and `make`:

```
git clone https://github.com/iammhador/onism.git
cd onism
make test
make install
```

More: [Linux](docs/INSTALL-LINUX.md#build-from-source), [Android](android/README.md#build-it-yourself), [helping out](CONTRIBUTING.md).

## Licence

Copyright © 2026 iammhador and the ONISM contributors.

[GNU General Public License, version 3](LICENSE). You may use, change and share ONISM. If you give a changed version to others, give them its source under the same licence.

ONISM contains work by other people: [THIRD_PARTY.md](THIRD_PARTY.md).
