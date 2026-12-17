# Claude Code from anywhere

This page is for people who use [Claude Code](https://claude.com/claude-code), a program by Anthropic that writes code in your terminal. ONISM doesn't need it, and isn't made by Anthropic.

You can see your sessions on all your computers, get a message when one is finished or waits for you, and answer from your phone.

![Two Claude Code sessions: one waits for permission, one is done](img/claude.webp)

## Set it up

Do this for each computer where you run Claude Code. It needs `tmux`, `bash`, and SSH.

1. Add the computer as a [server](servers.md#add-a-server).
2. Open it and select **Set up watcher**.

This changes three things on that computer: it adds hooks to `~/.claude/settings.json` (your own settings stay, and a copy is kept), adds a short block to `~/.bashrc`, and turns on monitoring. From then on, `claude` in a terminal starts inside `tmux`, so that you can reach it. **Turn off** on the same page removes the hooks and the block in `~/.bashrc`. Monitoring stays on, and has its own **Turn off**.

## Answer from your phone

- **It needs you:** you get a notification. Select **Allow**, **Deny** or **Reply**. ONISM must be unlocked on the phone.
- **It is finished:** the notification shows its last words.

On a phone, a message can take about 15 minutes, and you can miss one. Select **Go live** on the **Claude** tab to check every minute.

> **Read before you select Allow.** Claude then runs the command on your computer. **Allow** accepts the question that is open **now**. Is the notification old? Open the session first and look. To say no, select **Deny** before you write a reply.

## The Claude tab

**SSH** → **Claude** lists all sessions. The ones that wait for you are at the top.

| Button | What it does |
|---|---|
| **Open** | Opens the live terminal |
| **Reply** | Sends a message |
| **Send file** | Puts a photo or file in the project, in the folder `.onism-inbox` |
| **Changes** | Shows what changed in the code. From there: **Commit**, **Push**, or **Discard** |
| **Open site** | Opens the website that runs in that project |

**Commit** takes all changes, also new files. **Discard** puts the changed files back to the last commit, for good. New files stay.

## Start a new task

Under **New task**, choose the computer, select **Pick** to choose the project, write what Claude should do, and select **Start**.

## "Not in tmux"

This session was started in another way. ONISM sees it, but can't type in it. Close it where it runs, then select **Continue in tmux**.
