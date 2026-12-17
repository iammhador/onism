// Package desktop deals with what differs between Linux desktops: the
// session's variables, the terminal program, and how to install a helper
// program that is missing.
package desktop

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Env is the environment for using the desktop (a window, the clipboard):
// this process's, plus the session's variables from systemd. The web app
// often starts at login, before the desktop has set them.
func Env() []string {
	env := os.Environ()
	have := map[string]bool{}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		have[k] = v != ""
	}
	out, err := exec.Command("systemctl", "--user", "show-environment").Output()
	if err != nil {
		return env
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		k, _, ok := strings.Cut(sc.Text(), "=")
		switch k {
		case "WAYLAND_DISPLAY", "DISPLAY", "XAUTHORITY", "HYPRLAND_INSTANCE_SIGNATURE", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE", "DBUS_SESSION_BUS_ADDRESS":
			if ok && !have[k] {
				env = append(env, sc.Text())
			}
		}
	}
	return env
}

// Get reads one variable from an environment ("" if it isn't there).
func Get(env []string, key string) string {
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok && k == key && v != "" {
			return v
		}
	}
	return ""
}

// managers are the package managers ONISM can name a command for, in the
// order they are looked for: apt exists as an extra on Fedora and Arch, so
// it comes last.
var managers = []struct{ bin, install string }{
	{"pacman", "sudo pacman -S "},
	{"zypper", "sudo zypper install "},
	{"dnf", "sudo dnf install "},
	{"apt-get", "sudo apt install "},
}

// packages: the package a program is in, where it isn't the program's name.
// "" stands for every other package manager.
var packages = map[string]map[string]string{
	"wl-copy":     {"": "wl-clipboard"},
	"notify-send": {"": "libnotify", "apt-get": "libnotify-bin", "zypper": "libnotify-tools"},
	"ssh":         {"": "openssh-clients", "pacman": "openssh", "apt-get": "openssh-client"},
	"xdg-open":    {"": "xdg-utils"},
}

// Missing says that a program isn't installed and how to install it here:
// "wl-copy is not installed. Install it with: sudo apt install wl-clipboard".
func Missing(prog string) string { return missing(prog, exec.LookPath) }

func missing(prog string, look func(string) (string, error)) string {
	pkg := func(manager string) string {
		p := packages[prog]
		if n := p[manager]; n != "" {
			return n
		}
		if n := p[""]; n != "" {
			return n
		}
		return prog
	}
	for _, m := range managers {
		if _, err := look(m.bin); err == nil {
			return prog + " is not installed. Install it with: " + m.install + pkg(m.bin)
		}
	}
	return prog + " is not installed. Install the package " + pkg("") + " with your system's package manager"
}

// Terminal is the command that opens a new terminal window running argv:
// the desktop's own choice when it has one, else the first terminal found.
func Terminal(title string, argv []string) ([]string, error) {
	return terminal(title, argv, os.Getenv("TERMINAL"), exec.LookPath)
}

func terminal(title string, argv []string, preferred string, look func(string) (string, error)) ([]string, error) {
	has := func(p string) bool { _, err := look(p); return err == nil }
	run := func(pre ...string) []string { return append(pre, argv...) }
	// Omarchy: its launcher, with the window class its rules know.
	if has("xdg-terminal-exec") {
		if !has("omarchy-shell") {
			return run("xdg-terminal-exec"), nil
		}
		out := run("xdg-terminal-exec", "--app-id=org.omarchy.terminal", "--title="+title, "-e")
		if p, err := look("uwsm-app"); err == nil {
			out = append([]string{p, "--"}, out...)
		}
		return out, nil
	}
	// How each one takes the command to run.
	flag := map[string]string{"gnome-terminal": "--", "ptyxis": "--", "kgx": "--", "xfce4-terminal": "-x", "kitty": "", "foot": "", "wezterm": "start"}
	for _, t := range []string{preferred, "x-terminal-emulator", "ptyxis", "gnome-terminal", "kgx", "konsole", "xfce4-terminal", "ghostty", "kitty", "alacritty", "foot", "wezterm", "xterm"} {
		if t == "" || strings.ContainsAny(t, " \t") || !has(t) {
			continue
		}
		f, known := flag[filepath.Base(t)]
		switch {
		case !known:
			return run(t, "-e"), nil
		case f == "":
			return run(t), nil
		}
		return run(t, f), nil
	}
	return nil, errors.New("no terminal program was found (set TERMINAL to yours)")
}
