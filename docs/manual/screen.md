# See another computer's screen

See the desktop of your computer on your phone, and use it: click, scroll and type. It goes through SSH, so you don't open anything new to the network.

![The desktop of another computer, shown in ONISM](img/screen.webp)

## What the other computer needs

1. It is a server in ONISM and the connection works. See [Add a server](servers.md#add-a-server).
2. Somebody is logged in on its desktop.
3. One program that shows the screen:

| Desktop there | What to do |
|---|---|
| Hyprland, Sway and similar | Open **Screen**. If `wayvnc` is missing, ONISM shows the command to install it. |
| A desktop on X11, KDE, or a Mac | Turn on a VNC server there, such as TigerVNC, x11vnc, Krfb, or Screen Sharing on a Mac. ONISM finds it and asks for its password once. Give it a strong password, and let it accept only connections from the computer itself, if it has that choice. |
| GNOME on Wayland | Not possible. GNOME shares its screen in another way (RDP). |

## Open it

Open the server and select **Screen**.

## Use it with your fingers

| You do | It does |
|---|---|
| Slide | Moves the pointer |
| Tap | Click |
| Tap with two fingers | Right click |
| Slide with two fingers | Scroll |
| Pinch | Zoom |
| Press and hold, then slide | Drag |

The **mouse** button changes to direct touch: a tap clicks where your finger is.

The **keyboard** button opens your phone's keyboard. The row of keys has Super, Ctrl, Alt, Shift, arrows and F1 to F12. Super, Ctrl, Alt and Shift wait for your next key.

## Hear it

The **speaker** button plays the computer's sound on your phone. This works with Linux computers that have `parec`:

- Arch: the package `libpulse`
- Debian, Ubuntu, Fedora: the package `pulseaudio-utils`

With `ffmpeg` there too, sound uses about 50 MB an hour. Without it, about 13 times more.

## A slow picture

Select **···** → **Picture** → **Light**. ONISM stops the picture when you leave the app for 45 seconds, and closes it when ONISM locks.
