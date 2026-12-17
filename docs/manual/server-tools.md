# Files, Docker and other tools

Open **SSH** and select a server. Everything on this page is there.

![A server's page: numbers, running websites and buttons](img/server.webp)

## Files

![The files on a server](img/files.webp)

- Select a folder to open it, and a file to see what you can do with it: download, edit, rename, permissions, delete.
- **Upload** sends files to the folder that you see. On a computer you can also drop files on the page. ONISM asks before it replaces a file with the same name.
- Text files up to 1 MB open in an editor. If the file changed on the server while you were editing, ONISM asks before it replaces it.
- **Terminal here** opens a terminal in this folder.

> Deleting on a server is final. There is no Trash for files there.

## Docker

Lists the containers, with **Logs**, **Shell**, **Restart**, **Stop** and **Start**. Your user on the server must be allowed to use Docker.

## Services

Lists the system's services. The ones that failed come first. **Logs** shows why, and **Restart** starts one again.

## Processes

Shows what uses the processor and the memory now. **Stop…** ends a program. If it doesn't stop, choose **Force stop**.

## Security check

![The security check, with things to fix](img/security.webp)

Looks for waiting updates, failed logins, open ports, and risky SSH settings. Each point says what to do. The button next to it opens a terminal with the command typed, but **not run**. Read it, then press Enter yourself.

## Port forwards

For something that runs on the server but isn't open to the internet, such as a database.

- **Local:** a port on your device leads to the server. Example: port `5432` here goes to `localhost` port `5432` there.
- **Remote:** a port on the server leads to your device. This lets others on the server see something that runs here.

**Start and save** keeps it for next time.

## Websites running

A watched computer shows the websites that run on it, such as a development server. **Open** shows one in your browser. If only the server itself can reach it, ONISM opens it through SSH.

## Shut down your own computer

For your own Linux computers, not for rented servers.

1. **Settings** → **Advanced** → **Your computers** → **Mark as mine**.
2. The computer's page now has **Shut down**.

ONISM first shows what runs there: Claude Code and `tmux` sessions, code projects with unsaved work, and other people who are logged in. **It doesn't see open documents in other programs, so save those first.** You have one minute to select **Cancel**. The first time, the computer must allow it once. ONISM shows you how.
