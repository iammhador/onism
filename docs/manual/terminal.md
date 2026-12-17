# The terminal

![A terminal on a server, inside ONISM](img/terminal.webp)

Open **SSH**, and select **Terminal** on a server.

## It keeps running

The terminal runs in `tmux` on the server. Close the tab, lose your Wi-Fi or lock the phone: your program goes on. Open it again from **Sessions**.

- The server needs the program `tmux`. On Debian and Ubuntu: `sudo apt install tmux`.
- **Shell** on the server's page is a plain terminal without `tmux`. It stops when you close it.

## Close or end

Select **×** on the tab. ONISM asks:

- **Keep running** closes the tab only. The work on the server goes on.
- **End session** stops it on the server too.

## Keys on a phone

Above the keyboard is a row of keys. Slide it sideways for more.

| Key | What it does |
|---|---|
| Key picture | Types a saved password where the cursor is. Use it only when the server asks for a password, for `sudo` for example, then press Enter. At a normal prompt everybody can read it. |
| **</>** | Types one of your snippets |
| Clipboard | Pastes |
| Pencil | Opens a box for a long text |
| **ctrl**, **alt** | Select it, then a letter: Ctrl, then C |
| Arrows | Hold to repeat |

Slide one finger over the text to scroll back. Two fingers change the text size.

## Keys on a computer

| Keys | What they do |
|---|---|
| Ctrl+Shift+C | Copy |
| Ctrl+Shift+V | Paste |
| Ctrl and + or − | Text size |

The **···** menu has more: find in the text, two terminals side by side, and typing in several servers at once.

## Snippets: commands that you use often

1. **SSH** → **Snippets** → **New snippet**.
2. Give it a name and type the command.
3. **Run** it on one or more servers, and see the output of each.

A part between double braces is asked for each time: `tail -n {{lines}} /var/log/syslog`.

## Colours

Open a server → **Terminal look**. Choose **Red** for a server where mistakes hurt, and you always see where you are. **For this server** saves it for all your devices.

## Slow connection

On a slow connection, what you type shows at once, with a thin line under it. The line goes when the server answers. Passwords are never shown this way. You can turn this off under **···** → **Instant typing**.
