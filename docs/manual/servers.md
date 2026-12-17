# Add and watch servers

The **SSH** tab is for computers that you log in to over SSH: a rented server, a Raspberry Pi, or your own computer at home. They sync to all your devices, like everything in ONISM.

![The server overview: processor, memory, disk and network of each server](img/servers.webp)

## What you need

- The address of the server: a name or an IP address
- A username there
- A password or an SSH key
- SSH running on the server. A rented server nearly always has it.

## Add a server

1. **Add** → **Server**.
2. Type a name, the **Host**, and the **User**. The port is 22 when you leave it empty.
3. Type the password. Is your key already on the server? Then leave the password empty, and choose the key afterwards: see below.
4. **Save**.
5. Open **SSH**, select the server, and select **Test connection**.

### The first connection

ONISM shows the server's fingerprint and asks you to **Trust** it. Compare it with the one from your hosting company if they show it. After that, ONISM refuses to connect if the fingerprint ever changes. Did you install the server again? Open it, select **Forget identity**, and trust it once more.

### Use a key instead of a password

A key is safer than a password.

1. **SSH** → **Keys** → **Make a key**, or **Import a key** for one that you have.
2. Open the server → **SSH key**.
3. Is the key not on the server yet? Select **Install and use**. ONISM logs in with the saved password, adds the public half of the key to the server, and checks that it works. Is it there already? Select **Just use**.

### Many servers at once

**SSH** → **Import**. Paste your SSH config, a CSV file with the heading `name,host,port,user`, or one server on each line, such as `web deploy@203.0.113.10:22`. On Linux, **Import ~/.ssh/config** reads your own file. It also copies your key files into ONISM, encrypted, so that your phone can use them. Untick that box if you don't want it.

## Watch a server

Open the server and select **Turn on monitoring**. ONISM adds a key to the server that can do one thing: read processor, memory, disk, the names of running sessions and websites, and Claude Code's last messages. It can't open a shell or change anything.

You then get:

- live numbers on the overview, and a chart of the last 24 hours
- a notification when the server goes down or comes back
- a notification when the disk is over 90% or memory over 92%

**Alerts** changes those limits for one server.

| Where ONISM runs | How often it checks |
|---|---|
| Linux, with the background services | every 2 minutes |
| Android | about every 15 minutes |

ONISM tells you after two failed checks: after about 4 minutes on Linux, and about 30 on a phone. It can only tell you when it is running itself. With your computer off and no phone app, nobody checks.

## Watch a website

1. **SSH** → **Sites** → **Watch a website**.
2. Type the address.

You get a notification when the site is down or back, 14 days before its certificate ends, and 30 days before its domain ends.

![Watched websites, with the days left for the certificate and the domain](img/sites.webp)

## It doesn't connect

| Message or problem | What to do |
|---|---|
| It takes long, then fails | Is the server on? Is the address right? Does a firewall block port 22? |
| Connection refused | SSH isn't running there, or it uses another port. |
| The password or key is refused | Check the username. Many servers don't allow a password for `root`. |
| The identity changed | The server was installed again, or somebody is between you and the server. Ask before you trust it. |
| A server in a private network | Your device must be in that network too, for example with Tailscale or a VPN. |
| Up, but no numbers | Open the server and select **Turn monitoring on again**. |
