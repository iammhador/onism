# ONISM guide

Notes, passwords, reminders, calendar and your servers, encrypted on your devices. Sync goes through a storage bucket of your own, if you want it.

New here? Install first: [Linux](INSTALL-LINUX.md) or [Android](INSTALL-ANDROID.md). Then [sync your devices](SYNC-CLOUDFLARE-R2.md).

With pictures, and one page for each topic: [the documentation](https://iammhador.github.io/onism/docs/).

## Adding something

You never have to remember any syntax. Pick the way that is closest.

1. **The app.** Tap **ADD**, pick what it is, pick where it goes, type, **Save**.
2. **Terminal.** For when you're already in one: `onism note @webshop fix the logo`. All commands are in the [terminal part](#terminal) below.
3. **Share to ONISM (phone).** In any app tap Share → **ONISM**. A link becomes a Link, text becomes a Note. Pick where it goes and Save.
4. **Widget (phone).** Settings → Home screen → **Add**. It shows the next meeting or reminder and has **+ NOTE** and **+ REMIND** buttons.

On the Omarchy desktop there are also keyboard shortcuts and a menu: see [Omarchy](#omarchy).

## What kind of thing is it?

- **Note**: anything to remember. Ideas, what a client asked, what was decided.
- **Reminder**: something with a time. You get a notification 10 minutes before and at the time.
- **Meeting**: a time, who it's with, a link. Comes with Agenda / Notes / Action items. Tick action items in the app.
- **Login**: a website or app login. Username, address, and a password (typed or generated).
- **Server**: host, user, port, and an optional password or key.
- **Secret key**: one secret value, like an API key (`env` in the terminal).
- **Link**: an address worth keeping.
- **Work log**: one line about what you did today. All of a day's lines go into one log.

## Where does it go? (places)

A **workspace** is a big box. A new ONISM has two: `personal` and `work`.
A **project** lives inside a workspace: `work/webshop`, `work/mobileapp`.

- To start a new project, use it once: pick **New project** in the app, or type `@work/webshop`. It exists from then on.
- After that, the project's own name is enough: `@webshop` finds `work/webshop` by itself.
- The **default place** is used when you don't pick one. Change it in Settings → Advanced → **Places**. Each device has its own.
- Short names that don't match a project go in `~/.config/vault/config.toml` under `[alias]`, for example `ms = "work/mobileapp"`.
- **Manage places in Settings → Advanced → Places.** Tap a place to make it the default, **Rename** it, **Archive** it (hidden, can come back) or **Delete** it. Deleting a project deletes what's in it on every device. Deleting a workspace destroys its key everywhere, so nothing in it can be read again (old backups still have it). **+ Add** makes a new workspace.

## Look

Settings → **Appearance**: **Auto** (follows the device), **Dark** or **White**, and an accent colour. It's saved per device, so each one can look different.

Every place has a colour dot, picked from its name so all devices agree. To choose one yourself: Settings → Advanced → Places → tap the place → pick a colour (saved per device).

- **App icon (phone):** Settings → **App icon**. Ten icons to choose from. The logo inside the app follows your choice. **Use my own picture…** adds one more ONISM icon with your picture to the home screen (Android lets an app switch only between icons it comes with).
- **Lock screen:** the time, a greeting, and a dial around the logo that lights one mark for each character you type.

## Files and photos

Open an item → **Attach a file or photo** (or **Photo or file** in the ADD form). Big photos are made smaller first. Each file can be up to 15 MB. Files are encrypted and sync to your other devices like everything else. Tap a file to view it, save it, or open it in another app. **Remove** takes it off the item.

## Trash, backups and import

- **Trash:** a deleted item can be brought back for 30 days: tap **UNDO** on the message, or Settings → **Trash** → **Restore**. It works across devices. **Empty trash** removes items from the list for good.
- **Backups:** one encrypted backup a day, automatically. The newest 14 (5 on the phone) are kept on the same device. Settings → **Backups**: **Back up now**, **Restore**, or save one to a USB stick. Restore only adds what's missing. It never undoes later changes. On a new device, select **I have a backup file** on the first screen, not **Start fresh**.
- **A backup on the same device doesn't help when the device is lost or broken.** Save one somewhere else now and then, or use sync.
- **A backup needs your passphrase.** Without it nobody can open it, also not you.
- **Import:** Settings → **Import** from Google Keep (the Takeout .zip, photos included), Bitwarden (unencrypted .json export: delete that file afterwards) or text files (.txt/.md, alone or zipped). Importing the same file twice adds nothing.

## Password health and calendar

- Settings → **Password health** lists weak, reused and year-old passwords of your logins and servers. Tap one to change it.
- Settings → **Calendar**: copy the link into a calendar app on this computer (it updates by itself while ONISM is unlocked), or **Download .ics** and import it into Google Calendar (Settings → Import & export).

## Times

Any of these work in the app's time box, or after `!` in the terminal:

- `today 18:00`, `tomorrow 10:00`, `tomorrow 3pm`
- `mon 10:00` (next Monday), `fri`
- `25/12 09:30` (day/month), `2026-12-25 09:30`
- `+2h`, `+30m`, `+3d` (from now)

Reminders and meetings notify you 10 minutes before and at the time. This works while ONISM is locked. A meeting is never "late": one hour after its start it counts as over.

## Renewals (subscriptions, bills, domains)

Things that come back on a date: the internet bill, a subscription, a domain, a server, rent. **TODAY → Renewals** lists them, soonest first, with what they cost a month and a year.

- **Add one:** a name, the next date, how often it comes back (weekly, monthly, every 3 months, yearly, or once), and optionally the amount (`9.99 USD`, `$9.99`).
- **Notices:** ONISM tells you some days before (you choose: on the day, 1, 3, 7, 14 or 30 days) and again on the day, also while locked.
- **Paid** moves it to its next date (a bill on the 31st stays on the 31st, or the month's last day). A one-off closes. **Undo** is in the message that follows.
- **A domain:** type its name and tap **Find the date**: ONISM asks the public registry when it ends and fills the date in. (**SSH → Sites** also watches a website's domain and certificate.)
- Each one is a reminder with extra fields (`renew`, `amount`, `remind`), so it syncs, shows in DAYS and can be found in ALL.
- On the phone, long-press the ONISM icon → **Renewals**.

## Tags

Tags group things across places, for example a person or a topic: `sam`, `urgent`, `invoice`.
In the app just type them. In the terminal write `+sam` (a `#` after a space starts a comment in the shell).

## Project page, pin and archive

- **Project page:** tap the place name on any item (for example `work/webshop`), or pick a place in ALL and tap **PROJECT PAGE**. It shows what's coming up, open action items, logins and links, notes and the work log for that project, plus **Add here**.
- **Pin:** the **Pin** button on an item keeps it at the top of TODAY and of every list.
- **Archive:** the **Archive** button hides an item from lists, the calendar and reminders without deleting it. **Archive project** on a project page hides a finished project in one go. Find archived things with the **Archived** chip in ALL. **Bring back** restores them.

## Sending things out

**Share** on an item sends its text (title, time, fields, notes, never passwords) through Android's share menu. On a computer it copies the text. In a terminal: `onism share <id>`.

## Finding things

- **TODAY tab**: how many things are late and coming up (tap to jump to them), what's due, next meetings, today's log, recent items.
- **DAYS tab**: a calendar. Tap a day to see its meetings, reminders, log and notes.
- **ALL tab**: a search box, and **Filters** for place, type and tag (the ones in use show next to it; tap one to clear it).
- **On a wide screen** the tabs sit on the left, TODAY and DAYS use two columns, and an opened item or Settings opens on the right while the list stays in reach.

## Passwords

- In the app, a login's password shows as dots. Tap **Copy** or **Reveal**.
- Copying puts it on the clipboard for 20 seconds, then clears it. On the phone this happens even if Android closes ONISM in the meantime.
- **On Linux** copying needs a small helper: `wl-clipboard` on Wayland, `xclip` or `xsel` on X11. On X11 a clipboard history program may keep a copied password, because X11 has no way to mark it as secret.
- In the terminal a password is never part of the command. ONISM asks in a hidden prompt, or press Enter to generate a strong one.
- **Autofill (phone):** Settings → **Autofill** → **Turn on**, and pick ONISM as the phone's autofill service. Then, on a login screen in any app or website, your saved logins show above the keyboard and under the username box. Tap one to fill the username and password (fingerprint first if ONISM is locked). In Chrome, also turn on Chrome → Settings → Autofill services → **Autofill using another service**, then restart Chrome.
- A login is offered only on the website in its **URL** (and that site's subdomains), so a look-alike site gets nothing. For an app, pick the login once with **Search ONISM…** and keep **Remember for this app** ticked. Next time it's offered straight away.
- Filling a login into a site it isn't saved for asks first and shows the site's address in red.
- **Save from the phone:** when you type a password in an app or website, Android asks **Save to ONISM?**, also when the email and the password are on two screens. Tap **Save**: ONISM (fingerprint first if locked) offers to save a new login, with the name and username filled in, or **Update password** when that site already has your login with the same username. If it's already saved, nothing changes.
- On Android 14 and later, Android doesn't let ONISM open a screen there. Tapping **Save** saves a new login straight away and a notification confirms it (tap it to open the login). A changed password, or a locked ONISM, gets a notification instead: tap it to review and save.
- On a change-password form ONISM saves the **new** password (and still fills the current one). A PIN box or a card's number or security code is never filled or saved.
- **Pick the website when you add a login.** ADD → Login → start typing in SITE OR APP: your own sites and well-known ones (Gmail, Facebook, GitHub…) appear. Tap one and the name and the exact sign-in address are filled in. A well-known site's login is offered on all its addresses and apps (a Google login on gmail.com, youtube.com and in the Gmail app).
- **Badly saved websites are fixed for you.** After unlocking, a website saved as a bare word ("gmail") or without https:// is corrected, and a login with no website whose name is exactly a well-known site gets its address. Settings → Password health → **Websites** lists what was fixed (with **Undo**) and logins autofill can't place yet, with a one-tap suggestion.
- **Leaked passwords:** Settings → **Password health** → **Check for leaks**, or `onism breach`. It asks Have I Been Pwned which of your passwords appear in leaked password lists, and lists the logins to change first. Your passwords never leave the device: only the first 5 characters of each one's SHA-1 hash are sent, and the match happens on your device. It runs only when you ask.
- **Fill on Linux:** `onism fill <login>` types the username, Tab and the password into the window you're in. Start it from a keyboard shortcut, or add `--delay 5s` and click in the login box in that time: otherwise it types the password into the terminal. It needs `wtype`, and a desktop that allows it, such as Hyprland or Sway. It doesn't work on GNOME or X11. ONISM has no browser extension.

## 2FA codes

- A login can keep its **2FA key**, the code-generator key a site shows when you turn on two-step login ("can't scan the QR code? enter this key"), or the `otpauth://` link. Add it in **ADD → Login → 2FA key**, or on an existing login: **Edit → 2FA key → Add**. Logins imported from Bitwarden already have theirs.
- The login then shows the current 6-digit **2FA code** with the seconds left. Tap **Copy**. On the phone, autofill fills the code into the code box too.
- In a terminal: `onism otp github`.
- The key never leaves the device's ONISM engine. Only codes are shown. Keep the site's backup codes somewhere safe as well.
- A password and its 2FA key in one place is easier, but less safe than two places. For your most important accounts, think about keeping the 2FA key in another app.

## Servers (SSH tab)

The **SSH** tab is a full SSH app inside ONISM, on Linux and on Android. Your servers are ONISM `server` items (host, user, port, and a password or key), so they sync to all your devices.

- **Overview:** one card for each server: its name and icon, the system it runs, and rings for **CPU**, **memory**, **disk** and **network** speed (up and down). A ring turns amber from 75% and red from 90%. Below: how long it has been up, how many people are logged in, and a **Terminal** button. Tap the card for the server's page. While the Overview or a server's page is open, the numbers refresh by themselves every few seconds (a green **Live** mark shows it); **Check** looks at everything again, websites included.
- **Import:** **Import** on the Overview adds many servers at once. Paste (or choose a file with) an SSH config, a CSV with a heading line (`name,host,port,user`), or one server a line (`web deploy@203.0.113.10:22`). On Linux, **Import ~/.ssh/config** reads this computer's own SSH config, and can bring the key files in too (kept encrypted in ONISM, so the phone can log in as well). Servers you already have are skipped. Termius has no export file, so copy your hosts into a list, or use the SSH config on your computer.
- **Icons:** every server gets an icon (a laptop if it has a battery, otherwise a guess from its name). To choose one, open the server and tap its icon, or open any item and tap **Icon**: pick a picture and a colour, or **Auto**.
- **First connection:** ONISM shows the server's identity (a SHA256 fingerprint) and asks you to **Trust** it. After that it refuses to connect if the identity ever changes (a rebuilt server: open the server → **Forget identity**, then trust again).
- **Terminal:** the server page → **Terminal**. It runs in tmux (which must be installed on the server), so it keeps running when you close the tab, lose Wi-Fi or lock the phone; open it again from **Sessions** or the server's **tmux sessions**. **Shell** is a plain terminal without tmux. Several tabs, **+** for another, **···** for text size, find, copy/paste, typing a saved password or snippet, split view (wide screens) and **broadcast typing** (what you type goes to several servers at once). On a computer: Ctrl+Shift+C / Ctrl+Shift+V copy and paste, Ctrl+plus/minus text size.
- **Ending a session:** the **power** key in the key row, **···** → **End session**, or the **×** on a tab. A tmux terminal asks: **Keep running** (the tab closes, the session stays on the server) or **End session** (it stops there too), so `exit` never has to be typed. A server's page lists its tmux sessions, each with its own end button.
- **Jump in:** the Overview keeps the servers you last opened a terminal on as one-tap chips.
- **Connection drops:** a tmux tab reconnects by itself when the network or the server comes back (the tab says "reconnecting…" or "can't reach … · trying again"), and right away when the phone wakes or Wi-Fi returns. Reloading the page or restarting ONISM (or the phone app) brings your open tabs back where they were. **Terminal** on a server that already has its tab open goes to that tab; **+** opens a new session.
- **Sessions** also lists **Running on your servers**: tmux sessions on your monitored computers that aren't open here (one left running from another device). Tap one to open it.
- **Instant typing:** on a slow connection (mobile data, a far-away server), what you type shows at once, faintly underlined, instead of waiting for the server to send each letter back; the server's reply then confirms it (the underline goes). Backspace is instant too. If the server shows something else, the guess simply disappears: nothing wrong is ever sent or kept. The first letter after Enter waits for the server, so a password prompt never shows what you type. **···** → **Instant typing**: when the connection is slow (the default; it measures the delay itself), always, or off.
- **Languages and emoji:** other scripts and emoji show in tmux as they are, not as `_`. (In scripts such as Bangla or Hindi, vowel signs can sit apart from their letter: the terminal draws one character per cell.)
- **Phone:** the terminal tabs sit at the bottom, above one row of keys that scrolls sideways.
- **Moving the cursor on the phone:** swipe along the keyboard's space bar (the Google keyboard's cursor gesture) and the terminal's cursor moves left and right; type or Backspace there to fix the middle of a command. Two spaces stay two spaces (the keyboard's "double-space full stop" is undone). The first four buttons are shortcuts: **key** types a saved password where the cursor is (a sudo or database prompt; it is never shown), **</>** types a snippet, **clipboard** pastes, **pencil** opens a writing box for a long message. Then Esc, Tab, sticky Ctrl and Alt (tap Ctrl, then a letter: Ctrl+C), arrows (hold to repeat), Shift+Tab, ⏎ (a new line in Claude Code), ^C ^D ^Z ^R ^L, Home/End, PgUp/PgDn and ^B (tmux).
- **Phone keyboard:** your normal keyboard with word suggestions and swipe typing; nothing is autocorrected, and the keyboard is asked not to learn what you type (so it may show an incognito mark). What you type is sent exactly: the keyboard's habit of moving a space (`cd ..` turning into `cd..`) is undone. **···** → **Keyboard** switches to plain keys (no suggestions), which some keyboards handle better. If something still comes out wrong, **···** → **Keyboard report** shows what the keyboard sent (letters are hidden) so you can copy it into a bug report.
- **Terminal look:** a server page → **Terminal look**, or **···** → **Look** in a terminal. Thirteen colour themes (ONISM follows the app; **Red** for production, **Amber** for staging, **Green** for safe ones; Dracula, Nord, Tokyo Night, Gruvbox, Monokai, Solarized, two light ones) and five fonts (System, JetBrains Mono, Fira Code, Source Code Pro, IBM Plex Mono). **For this server** saves it on the server, so every device shows that server the same way and its tab carries a colour stripe; **For all** sets this device's look for servers without their own.
- **Scrolling on the phone:** slide one finger up or down to scroll back, also inside tmux and Claude Code. Two fingers change the text size. After scrolling back in tmux, just type: the terminal leaves the scroll view first, so nothing you type is lost. On a phone on its side with the keyboard up, the tab bar hides to leave room for the text. Back closes an open menu first, then the terminal.
- **Files:** browse, upload (or drop files on the page on a computer), download, edit text files, rename, permissions, delete, and **Terminal here**.
- **Tools** on a server page: **Docker** (containers, logs, shell, restart), **Services** (failed ones first, logs, restart), **Security check** (updates, failed logins, open ports, password and root login; each fix opens a terminal with the command typed but not run), **Processes** (what is using the CPU and memory right now, by CPU or by memory; **Stop…** ends one, **Force stop** if it will not go, and a process owned by root opens a terminal with the `sudo kill` typed but not run), **Port forwards** (**Local**: a server port on this device, like `ssh -L`; **Remote**: a port on the server that leads to this device, like `ssh -R`, for showing something that runs here; saved ones start with one tap), **Terminal look**, **Run a command**, **SSH key**, **Test connection**.
- **Keys:** **Make a key** (ed25519) or **Import a key**; the private half stays encrypted in ONISM. On a server: **SSH key** → **Install and use** adds it to the server's `~/.ssh/authorized_keys` and checks a key-only login works. **Known servers** lists trusted identities.
- **Last 24 hours:** a monitored server's page has a chart of the last day: tap **CPU**, **Memory**, **Disk** or **Load** to switch. Red bands are times it was down; an empty stretch means no numbers (asleep or off). The dashed line is your alert limit. Tap or move along the chart to read the value at that time. Overview cards show a small CPU line for the day.
- **Monitoring:** a server page → **Turn on monitoring** adds a read-only key to the server (it can only read CPU, memory, disk, running websites and sessions, and Claude Code's last messages: no shell, no forwarding). You get a notification when a server goes down or comes back, a disk passes 90%, memory 92%, or a laptop's battery is low. **Alerts** on the server page sets your own limits for that server: disk, memory, and CPU (off unless you set it; it must stay above the limit for three checks in a row), or switch one off. Linux checks every 2 minutes (with the background services installed), the phone about every 15 minutes.
- **Snippets:** your own saved commands (**Snippets → New snippet**, or **New snippet** in the terminal's snippet list). **Run** on one server or several at once and see each output, or type it into the open terminal. A part in double braces is asked for each time: `tail -n {{lines}} {{file}}`.
- **Websites running:** a monitored computer shows the websites it is serving (a dev server like `npm run dev`, a site in a container) as small buttons on its card, in **Websites running** on its page (with the project folder), and on the **Claude** tab. Tap one to open it in the browser. One that listens on every address opens straight over Tailscale (`http://<the computer's address>:<port>`); one that only listens on localhost, the usual default for a dev server, opens through an SSH tunnel to a port on this device (the **Sessions** tab lists it, with **Stop**). **SSH** next to **Open** goes through the tunnel when a firewall blocks the direct way. To open a dev server straight over Tailscale, start it on every address: `npm run dev -- --host` (Vite), `next dev -H 0.0.0.0`, `python -m http.server --bind 0.0.0.0`. A computer whose monitoring was turned on by an older ONISM needs **Update monitoring** on its page first.
- **Sites:** **Watch a website**: down/up, SSL certificate (warned 14 days before it ends) and domain expiry (30 days).
- **On Linux** the item page also has **Terminal app** (ssh in your own terminal, a saved password copied to paste), and `onism ssh <server>` in a terminal.
- **If a server shows Up but no gauges:** its card says why. "Monitoring stopped · tap to fix" means the server no longer accepts ONISM's monitor key, or answers it without numbers (running websites go missing too): open it and tap **Turn monitoring on again**. "No numbers right now" is a passing hiccup; ONISM keeps trying, and the last numbers stay on screen meanwhile.

### The screen: see and control a computer

A server's page → **Screen** shows its desktop, on the phone or in the browser, and lets you use it: click, scroll, type. It works like a VNC app, but everything goes through the SSH connection ONISM already has, so no VNC port is ever open to the network.

- **Hyprland, Sway and similar desktops:** the computer needs one small program, wayvnc. If it's missing, ONISM says so and opens a terminal there with the command typed. After that **Screen** just opens, without a password: ONISM starts wayvnc only while you watch, and stops it when you close.
- **Other computers:** ONISM finds the VNC server running there (TigerVNC, x11vnc, Krfb, Screen Sharing on a Mac) and asks for its password once. **Screen settings** on the server's page sets the port, user name and password by hand. GNOME shares its own screen over RDP, which ONISM can't show.
- **Someone has to be logged in** on that computer: wayvnc shows the desktop that is running. A locked screen can be unlocked from here (the **key** button types a saved password).
- **Fingers, as a touchpad (the usual):** slide to move the pointer, tap to click, two fingers tap for a right click, two fingers slide to scroll, pinch to zoom (the view follows the pointer). Press and hold, then slide, to drag; press and hold alone is a right click. Three fingers tap for a middle click.
- **Direct touch:** the **mouse** button switches to it. A tap clicks where your finger is, one finger scrolls, two fingers move the zoomed picture.
- **Keys:** the **keyboard** button opens the phone's keyboard, with its suggestions. The row has Esc, Tab, Super, Ctrl, Alt, Shift, arrows and F1 to F12. Super, Ctrl, Alt and Shift stay down for the next key or click (Super, then 2, goes to workspace 2 on Hyprland). Super twice presses it alone.
- **Text:** the **paste** button types text there or puts it on its clipboard. When something is copied there, ONISM offers to copy it here too; nothing from your phone's clipboard is sent by itself.
- **Sound:** the **speaker** button plays the computer's sound on your phone, and it stays on for next time until you tap it again. It comes through SSH too, at about 14 KB a second (50 MB an hour). The computer needs `parec` (package `libpulse` on Arch, `pulseaudio-utils` on Debian, Ubuntu and Fedora); without `ffmpeg` there it still plays, but uses about 13 times the data. The computer keeps playing as well: turn its volume down if you don't want that. On Bluetooth and HDMI outputs that can make the phone quieter too. Linux computers only.
- **···** has **Fit the whole screen**, **Turn sideways** (phone app), **Picture** (Sharp, Balanced, or Light for mobile data), **Look only** (nothing you touch is sent), **Next monitor** and **Ctrl+Alt+Del**.
- **If it doesn't open**, a message says why and stays, with **Try again**. The program has to be installed on the computer you want to see, so on each one.
- It reconnects by itself when the network drops, pauses when ONISM is out of sight for 45 seconds, and closes when ONISM locks.

### Shutting down your own computer

For your own computers only, not servers. **Settings → Advanced → Your computers:** tap **Mark as mine** on each of your own computers. Those get a **Shut down** button on their page in SSH and a power button on their Overview card.

- ONISM first checks what would be lost and lists it: Claude still working or waiting for you, git projects with changes not committed or commits not pushed, open tmux sessions, other people logged in, and whether it is the computer you're using ONISM on.
- **Shut down in 1 minute** gives you a minute to change your mind: a banner says when, with **Cancel**. The computer shows a notification too, and `shutdown -c` there cancels it as well.
- **The first time** on each computer, Linux asks for an admin password to shut down over SSH. ONISM offers **Allow shutdown from ONISM**: it leaves a small rule file that lets only your login shut that computer down (nothing else), and opens a terminal there with the command to install it already typed. Press Enter and type your password once (the **key** button can type the saved one). Then tap **Shut down** again.

### Claude Code from anywhere

This part is for people who use [Claude Code](https://claude.com/claude-code). ONISM doesn't need it.

On each computer where you run Claude Code (it needs sshd running): the server page → **Set up watcher**. ONISM adds a small hook script and four hooks to `~/.claude/settings.json` (your other settings stay; a backup is kept) and turns on monitoring. It also makes `claude` typed in a terminal there start inside tmux by itself (named after the folder and time, like `claude-shop-1209-0930`), so every session can be watched and answered from the phone. That needs bash and tmux; a short block is added to `~/.bashrc`. Inside tmux already, or `claude -p …`, it runs as usual; `CLAUDE_NO_TMUX=1 claude` skips tmux once. **Turn off** on the same page takes the hooks, the tmux wrapper and the `.bashrc` block out again.

- **Sessions outside tmux** (started before the watcher, or in an editor) show **Not in tmux**: ONISM sees them but can't type into them. **Continue in tmux** reopens the same conversation (`claude --resume`) in tmux on that computer; close it where it was open first, or both write to the same conversation.

- **Notifications** when Claude **finishes** (with its last words) or **needs you** (a permission question or waiting for input). On the phone, answer from the notification: **Reply**, or **Allow** / **Deny** a permission question. Claude must run in tmux for this: start it from ONISM (**Claude** on the server page, or **New task**) and it is.
- **CLAUDE** tab: every session on every computer, waiting ones first, with **Open** (the live terminal), **Allow/Deny**, **Reply**, **Send file** (a photo or file goes into the project's `.onism-inbox/`, then tell Claude to look) and **Changes**: the git diff, then **Commit**, **Commit & push**, **Push**, **Discard** or **Ask Claude…**.
- **"Can't reach …" in the CLAUDE tab:** this device reads a computer's sessions over SSH, so that computer must be on, accept SSH, and be reachable from here. For a Tailscale address, Tailscale must be on at both ends and the computer's firewall must let SSH in (with ufw: `sudo ufw allow in on tailscale0`). ONISM on that computer itself always sees its own sessions.
- **"Approve in your browser" (Tailscale SSH):** the computer runs Tailscale SSH in check mode, which answers on port 22 instead of its own SSH server and holds every login until it is approved on Tailscale's page. ONISM shows the link. To use ONISM's saved password or key instead, turn it off on that computer: `tailscale set --ssh=false` (its own SSH server must be running; `tailscale set --ssh` turns it back on). Monitoring and the Claude watcher need it off: Tailscale SSH doesn't keep the read-only monitor key to its stats.
- **New task:** pick a computer, a project (**Pick** lists its git projects) and write what Claude should do; it starts in tmux and you're told when it's done.
- **Open site:** a session whose project is serving a website (a dev server Claude started, in its folder or one below) gets **Open site** on its card. The **Websites running** list below the sessions has every site of the watched computers.
- **"… is serving shop :3000":** a notification when a computer starts a website in a project folder, at most once in six hours for the same one. On the phone, **Open** opens it in the browser when it opens straight over Tailscale; one on localhost only opens from its page in ONISM.
- **Usage:** tokens per day and per project, and when the 5-hour window resets (**Remind me** sets a reminder).
- **Go live** (phone): checks every minute instead of every 15, with an ongoing notification while it's on.
- An evening note in DAYS (tagged `claude`) sums up the day's Claude sessions.

### Morning summary

Every morning at 8 AM the phone sends one notification with what happened overnight and what today holds: Claude's finished work, servers or websites that went down (and whether they're back), certificates and domains running out, today's meetings and reminders, and renewals in the next week. If there is nothing to report, there is no notification. Tap it for TODAY, where the same summary sits at the top until 2 PM (**×** hides it for the day). In a terminal: `onism summary`.

## Terminal

Everything starts with `onism`. `onism help` shows the list, `onism guide` shows this guide.

Adding:

```
onism note @work/webshop +sam fix ui design and add logo
onism note @webshop                        a long note in your editor
onism add @webshop "Fix UI and logo" -- longer details go after the two dashes
onism remind @webshop tomorrow 10:00 send invoice
onism meeting @webshop mon 11:00 design review with=Sam url=https://meet.example.com/abc
onism add @webshop login cPanel user=admin url=https://cp.example.com:2083
onism add @webshop server "Cloud VPS" host=203.0.113.10 user=deploy
onism add @webshop env API_KEY
onism log @webshop fixed checkout bug
onism append <id or words> one more line
```

Reading:

```
onism ls @webshop          everything in a place
onism find logo            search
onism show <id>            read one item (passwords hidden)
onism get <id>             copy the password (clipboard clears in 20s)
onism get <id> user        copy another field
onism otp <id>             copy the current 2FA code
onism day / week           what's on
onism today                what's due (works while locked)
onism due                  reminders and meetings coming up
onism meetings --past      recent meetings
onism summary              what happened overnight and what today holds
onism places / tags        places and tags in use
```

Changing:

```
onism edit <id>            edit in your editor
onism done <id>            finish a reminder
onism pin <id>             keep at the top (unpin to undo)
onism archive @project     hide a finished project (unarchive to undo)
onism rm <id>              delete
onism resolve <id>         choose a version after a sync conflict
```

Passwords and servers:

```
onism fill <id>            type user + password into the focused window
onism breach               which saved passwords are in known data breaches
onism share <id>           the item as text, no passwords
onism ssh <server>         ssh in this terminal (a saved password copied first)
onism monitor              servers and websites now (--once checks again)
```

Keys, sync and backup:

```
onism init                 set up this device (--join: from your bucket)
onism unlock / lock        open and close (locks itself after 15 minutes)
onism status               what is unlocked, and the last sync
onism passwd               change the passphrase
onism ws                   list workspaces
onism ws add studio        add a workspace
onism rekey <workspace>    a new key for a workspace
onism sync                 sync now
onism remote set           connect this device to your bucket (show, rm)
onism export <folder>      encrypted backup
onism import <file>        restore a backup
onism serve --open         start the app and open it in the browser
```

Every item has a short id (like `cesajc`). Search words work in place of it. Words that only match as scattered letters of a title (`bank` in "Bob's annual check") are never enough on their own: ONISM lists the matches and asks, even with `-y`.

### A second passphrase for the most important logins

You can put some logins in a separate group with its own passphrase. Unlocking your usual passphrase doesn't open it.

```
onism ws add acme-prod --group high      asks for a new passphrase
onism unlock high
onism add @acme-prod login "ACME admin" user=superadmin
```

Reminders in such a group don't notify while it is locked, because their titles are not kept anywhere readable.

## Settings file

`~/.config/vault/config.toml` holds choices for one device. It never holds secrets. The app writes most of it for you.

```
default = "personal"          # where things go when you name no place
editor = "nvim"               # else $VISUAL, $EDITOR, nvim, vi
clip_clear_seconds = 20       # how long a copied password stays
lock_minutes = 15             # how long until it locks itself
remind_before_minutes = 10    # the early notice; -1 turns it off
serve_port = 8787             # the app's address

[alias]
ms = "work/mobileapp"
```

## Sync

- Set it up with your own Cloudflare R2 bucket: [full guide](SYNC-CLOUDFLARE-R2.md). In the app: Settings → **Sync** → **Set up**.
- Linux syncs every 5 minutes, the phone about every 15, and both sync right after you add something. **Sync now** is in the app's top bar.
- Only encrypted data goes to the bucket.
- ONISM locks after 15 minutes without use. Reminders still notify while locked, and sync goes on too. After a restart of the computer, unlock once so that sync can start again.
- **Two devices changed the same item before they synced?** Both versions are kept, and you choose. Lines added to a log or with `append` never conflict.
- **Files deleted in the bucket?** Every device has a full copy and puts back what is missing.
- **Passphrase changed on another device?** Unlock here with the new one.

## Fingerprint (phone)

After you unlock with the passphrase, ONISM offers **Turn on**. Or use Settings → **Fingerprint**. Then it asks for your fingerprint when you open it. After you press the lock button yourself, tap **Unlock with fingerprint**. If you add a new fingerprint to the phone or change the passphrase, type the passphrase once and turn it on again.

## Open the Linux app from another device (advanced)

The app on Linux listens only on the computer itself (`127.0.0.1`). Nobody on your network can open it. Keep it that way.

If you use [Tailscale](https://tailscale.com), you can reach it from your own devices. This is only needed on devices where ONISM can't be installed. A phone is better with the ONISM app.

1. On the computer: `tailscale serve --bg --https=8787 http://127.0.0.1:8787`
2. In `~/.config/vault/config.toml` add your own address, above any `[alias]` line: `serve_hosts = ["desktop.tail1234.ts.net:8787"]`
3. Restart the app: `systemctl --user restart vault-serve.service`
4. Print the sign-in link, and open it once on the other device: `echo "https://desktop.tail1234.ts.net:8787/#token=$(cat ~/.local/share/vault/serve.token)"`

That link is a key to the app. Don't send it to anyone.

## Updating ONISM

- **Linux:** Settings → **App** → **Update**. ONISM downloads the new version, checks its signature, makes a backup and installs it. More in [Install on Linux](INSTALL-LINUX.md#updating).
- **Phone:** when there is a new version, ONISM says so, with **Download**. Install the new `onism.apk` over the old one. Your data stays. More in [Install on Android](INSTALL-ANDROID.md#updating).
- Turn off **Check for updates** in Settings → **App** if you don't want ONISM to look by itself.

## Safety

- **Your passphrase cannot be recovered.** Nobody can reset it. Write it on paper and keep it in a safe place.
- Make a backup on a USB stick now and then: `onism export /path/to/usb`. Restore with `onism import <file>`.
- **Lost a device?** Stop its token at Cloudflare first ([how](SYNC-CLOUDFLARE-R2.md#if-your-token-leaks)). That keeps everything new away from the lost device. Then run `onism rekey <workspace>` on another device, which makes old versions of your passwords unreadable there and in the bucket. Then change the passwords that matter most.
- `onism rekey` also makes old versions of passwords unreadable. Backups from before still have the old key, so make a new backup and destroy the old ones.
- While ONISM is unlocked, other programs that run as your user can reach it. Lock it when you leave the computer.
- What ONISM protects against, and what not, is in [SECURITY.md](../SECURITY.md).

## When something looks wrong

- **"locked"**: unlock in the app, or run `onism unlock`.
- **"no workspace …"**: check the place's spelling. `onism ws` lists workspaces, `onism places` lists projects too.
- **Sync error**: `onism sync` shows the reason. The [sync guide](SYNC-CLOUDFLARE-R2.md#10-if-it-doesnt-work) explains the messages.
- **A sync conflict** (edited on two devices at once): the item shows **Conflict**. Tap **Compare and choose** to see both versions and keep one (or `onism resolve <id>` in a terminal). Until then both are kept, and pinning, editing or marking it done doesn't drop the other one.
- **"This item changed since you opened it"** when saving: something arrived meanwhile (a sync, a line added on another device). Copy your text, reopen the item and paste it in.
- **"Not connected" or "No access" in the browser**: the page has no sign-in key yet. Open the app with `onism serve --open`.
- **No notifications on the phone**: see [Install on Android](INSTALL-ANDROID.md#if-it-doesnt-work).

## Omarchy

[Omarchy](https://omarchy.org) is a Linux desktop. ONISM works on any Linux, but there it has extras. Install them with `--omarchy` (see [Install on Linux](INSTALL-LINUX.md#options)).

Keyboard shortcuts:

- **SUPER+ALT+N**: quick add. It asks step by step: what, where, title, tags, when.
- **SUPER+ALT+V**: search everything, pick an item, then copy the password or 2FA code, open the address, show, add a line, mark done, or **Send with LocalSend**.
- **SUPER+ALT+O**: add a line to today's work log.
- **SUPER+ALT+D**: the next 7 days.
- **SUPER+ALT+A**: open the app.
- **SUPER+ALT+P**: fill a login. Click the username box on a login page, press the keys, pick the login. ONISM types the username, Tab and the password. It doesn't press Enter, so you can check first.
- **SUPER+ALT+T**: screen text to a note. Drag over any text on the screen and it becomes a note (needs `grim`, `slurp` and `tesseract`).

The shortcuts are in `integrations/omarchy/bindings.lua`.

The **bar widget** shows a lock, and how many reminders are due. Click it to search, right-click to lock or unlock, middle-click to sync. Hover to see the next reminders and the last sync. See [its own page](../integrations/omarchy/bar-plugin/README.md).

## Nothing phones

The official app has no Glyph lights, because Nothing's library has no open licence. You can build the app with it yourself: see [android/README.md](../android/README.md#glyph-lights-nothing-phones-only). Then Settings → **Glyph lights** blinks the lights for a reminder while ONISM is open, and can count down the last 10 minutes before a meeting.
